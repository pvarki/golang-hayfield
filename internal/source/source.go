// Package source resolves an immutable OpenDefence build. No user-supplied URL is fetched.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const Repo = "pvarki/opendefence-platform"

var sha = regexp.MustCompile("^[0-9a-f]{40}$")
var tag = regexp.MustCompile("^v[0-9]{4}\\.[0-9]{2}\\.[0-9]+$")
var digest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var Pending = errors.New("No verified online package for this commit yet. Check the platform build and try again.")
var Changed = errors.New("The revision changed. Check the new build before deploying.")
var Unavailable = errors.New("Cannot verify the build with GitHub. Try again.")

type Build struct {
	Source  string
	SHA     string
	Version string
	Digest  string
	RunID   int64
	AssetID int64
	TIP     bool `json:",omitempty"`
}

func (b Build) Valid() bool {
	if !sha.MatchString(b.SHA) || !digest.MatchString(b.Digest) || !b.validVersion() {
		return false
	}
	if b.TIP {
		return b.Source != "main" && b.RunID == 0 && b.AssetID == 0
	}
	// Preserve the request format of previously signed PR packages for destruction.
	return b.RunID > 0 && b.AssetID > 0
}

type Client struct {
	Token, TerraformToken func(context.Context) (string, error)
	HTTP                  *http.Client
}

func New() (*Client, error) {
	token, err := appToken(Repo)
	if err != nil {
		return nil, err
	}
	tf, err := appToken(TerraformRepo)
	if err != nil {
		return nil, err
	}
	return &Client{Token: token, TerraformToken: tf, HTTP: &http.Client{Timeout: 12 * time.Second, CheckRedirect: noRedirect}}, nil
}
func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.getRepo(ctx, Repo, path, out)
}

func (c *Client) token(ctx context.Context, repo string) (string, error) {
	if repo == TerraformRepo {
		return c.TerraformToken(ctx)
	}
	return c.Token(ctx)
}

func (c *Client) getRepo(ctx context.Context, repo, path string, out any) error {
	token, e := c.token(ctx, repo)
	if e != nil || token == "" {
		return Unavailable
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+path, nil)
	if e != nil {
		return Unavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	r, e := c.HTTP.Do(req)
	if e != nil {
		return Unavailable
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return Pending
	}
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(out) != nil {
		return Unavailable
	}
	return nil
}

type runs struct {
	Runs []struct {
		ID                      int64
		Head                    string `json:"head_sha"`
		Branch                  string `json:"head_branch"`
		Conclusion, Event, Path string
	} `json:"workflow_runs"`
}

func (c *Client) Resolve(ctx context.Context, input string) (Build, error) {
	name, e := Canonical(input)
	if e != nil {
		return Build{}, e
	}
	if name != "main" {
		return c.preview(ctx, name)
	}
	var ref struct{ Object struct{ SHA string } }
	if e = c.get(ctx, "/git/ref/heads/main", &ref); e != nil {
		return Build{}, e
	}
	head := ref.Object.SHA
	if !sha.MatchString(head) {
		return Build{}, Unavailable
	}
	var list runs
	if e = c.get(ctx, "/actions/workflows/release.yml/runs?head_sha="+head, &list); e != nil {
		return Build{}, e
	}
	for _, r := range list.Runs {
		if r.Head != head || !tag.MatchString(r.Branch) || r.Path != ".github/workflows/release.yml" || (r.Event != "workflow_dispatch" && r.Event != "push") {
			continue
		}
		if r.Conclusion != "success" {
			return Build{}, Pending
		}
		var release struct {
			Tag               string `json:"tag_name"`
			Assets            []asset
			Draft, Prerelease bool
		}
		if e = c.get(ctx, "/releases/tags/"+r.Branch, &release); e != nil {
			return Build{}, e
		}
		var pin struct{ Object struct{ Type, SHA string } }
		if e = c.get(ctx, "/git/ref/tags/"+r.Branch, &pin); e != nil {
			return Build{}, e
		}
		if pin.Object.Type != "commit" || pin.Object.SHA != head || release.Tag != r.Branch || release.Draft || release.Prerelease {
			return Build{}, Pending
		}
		version := strings.TrimPrefix(r.Branch, "v")
		return selectAsset(Build{Source: name, SHA: head, Version: version, RunID: r.ID}, release.Assets)
	}
	return Build{}, Pending
}

type asset struct {
	ID           int64
	Name, Digest string
	Uploader     struct{ Login string }
}

func selectAsset(b Build, assets []asset) (Build, error) {
	for _, a := range assets {
		if a.Name != "online-zarf-package-opendefence-cloud-amd64-"+b.Version+".tar.zst" {
			continue
		}
		if b.AssetID != 0 || a.Uploader.Login != "github-actions[bot]" {
			return Build{}, Pending
		}
		b.AssetID = a.ID
		b.Digest = a.Digest
	}
	if !b.Valid() {
		return Build{}, Pending
	}
	return b, nil
}
func (b Build) Signer() string {
	if b.TIP {
		return ""
	}
	if b.Source != "main" {
		return "https://github.com/" + Repo + "/.github/workflows/preview.yml@refs/heads/main"
	}
	return fmt.Sprintf("https://github.com/%s/.github/workflows/release.yml@refs/tags/v%s", Repo, b.Version)
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (b Build) AcceptsURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return false
	}
	if b.TIP {
		return archiveURL(u, Repo, b.SHA)
	}
	return u.Host == "release-assets.githubusercontent.com"
}

func archiveURL(u *url.URL, repo, rev string) bool {
	return u.Scheme == "https" && u.User == nil && u.Fragment == "" && u.Host == "codeload.github.com" && u.EscapedPath() == "/"+repo+"/legacy.tar.gz/"+rev
}

func (b Build) DownloadURL(ctx context.Context, token string) (string, error) {
	if !b.Valid() {
		return "", Unavailable
	}
	return b.downloadURL(ctx, token, &http.Client{Timeout: 15 * time.Second, CheckRedirect: noRedirect})
}

func (b Build) downloadURL(ctx context.Context, token string, client *http.Client) (string, error) {
	if token == "" {
		return "", Unavailable
	}
	path := fmt.Sprintf("/releases/assets/%d", b.AssetID)
	if b.TIP {
		path = "/tarball/" + b.SHA
	}
	u, err := redirect(ctx, client, token, Repo, path, !b.TIP)
	if err != nil || !b.AcceptsURL(u.String()) {
		return "", Unavailable
	}
	return u.String(), nil
}

func redirect(ctx context.Context, client *http.Client, token, repo, path string, asset bool) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+path, nil)
	if err != nil {
		return nil, Unavailable
	}
	if asset {
		req.Header.Set("Accept", "application/octet-stream")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	r, err := client.Do(req)
	if err != nil {
		return nil, Unavailable
	}
	defer r.Body.Close()
	u, err := r.Location()
	if err != nil || r.StatusCode != http.StatusFound {
		return nil, Unavailable
	}
	return u, nil
}
