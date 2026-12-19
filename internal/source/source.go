// Package source resolves an immutable OpenDefence build. No user-supplied URL is fetched.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
}

func (b Build) Valid() bool {
	return sha.MatchString(b.SHA) && digest.MatchString(b.Digest) && b.RunID > 0 && b.AssetID > 0 && b.Source == "main" && tag.MatchString("v"+b.Version)
}

type Client struct {
	Token func(context.Context) (string, error)
	HTTP  *http.Client
}

func New() (*Client, error) {
	token, err := appToken()
	if err != nil {
		return nil, err
	}
	return &Client{token, &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) get(ctx context.Context, path string, out any) error {
	token, e := c.Token(ctx)
	if e != nil {
		return Unavailable
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+Repo+path, nil)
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

func Canonical(input string) (string, error) {
	if input == "main" {
		return input, nil
	}
	return "", errors.New("Unsupported source")
}
func (c *Client) Resolve(ctx context.Context, input string) (Build, error) {
	name, e := Canonical(input)
	if e != nil {
		return Build{}, e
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
	return fmt.Sprintf("https://github.com/%s/.github/workflows/release.yml@refs/tags/v%s", Repo, b.Version)
}

// Request a temporary URL for this release asset only. Never forward the
// GitHub credential or log the redirect (it is itself a short-lived secret).
func (b Build) DownloadURL(ctx context.Context, token string) (string, error) {
	if !b.Valid() || token == "" {
		return "", Unavailable
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("https://api.github.com/repos/%s/releases/assets/%d", Repo, b.AssetID), nil)
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := client.Do(req)
	if e != nil {
		return "", Unavailable
	}
	defer r.Body.Close()
	u, e := r.Location()
	if e != nil || r.StatusCode != 302 || u.Scheme != "https" || u.Host != "release-assets.githubusercontent.com" || u.User != nil {
		return "", Unavailable
	}
	return u.String(), nil
}
