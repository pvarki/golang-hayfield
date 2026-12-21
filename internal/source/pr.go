package source

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const repoID = 1110870409
const prefix = "https://github.com/" + Repo + "/pull/"

var pullPath = regexp.MustCompile("^/" + Repo + "/pull/([1-9][0-9]{0,8})(/(files|commits))?/?$")

func Canonical(input string) (string, error) {
	if input == "main" {
		return input, nil
	}
	u, e := url.Parse(strings.TrimSpace(input))
	if e == nil && u.Scheme == "https" && u.Host == "github.com" && u.User == nil && u.RawPath == "" {
		if m := pullPath.FindStringSubmatch(u.Path); m != nil {
			return prefix + m[1], nil
		}
	}
	return "", errors.New("Use a GitHub pull request link for " + Repo)
}
func version(number, head string) string { return "0.0.0-pr." + number + "." + head }
func (b Build) validVersion() bool {
	if b.Source == "main" {
		return tag.MatchString("v" + b.Version)
	}
	name, e := Canonical(b.Source)
	return e == nil && name == b.Source && b.Version == version(strings.TrimPrefix(name, prefix), b.SHA)
}

type pullRequest struct {
	Number       int
	State, Title string
	Base, Head   struct {
		SHA, Ref string
		Repo     struct{ ID int64 }
	}
}

func (pr pullRequest) sameRepo(id int64) bool {
	return pr.State == "open" && pr.Base.Repo.ID == id && pr.Head.Repo.ID == id && sha.MatchString(pr.Head.SHA)
}

func (c *Client) preview(ctx context.Context, name string) (Build, error) {
	number := strings.TrimPrefix(name, prefix)
	var pr pullRequest
	e := c.get(ctx, "/pulls/"+number, &pr)
	if errors.Is(e, Pending) {
		return Build{}, errors.New("Pull request not found")
	}
	if e != nil {
		return Build{}, e
	}
	if strconv.Itoa(pr.Number) != number || !pr.sameRepo(repoID) {
		return Build{}, errors.New("Only open, same-repository platform PRs can deploy")
	}
	head := pr.Head.SHA
	b := Build{Source: name, SHA: head, Version: version(number, head), TIP: true}
	body, err := c.archive(ctx, Repo, head)
	if err != nil {
		return Build{}, err
	}
	defer func() { _ = body.Close() }()
	const limit = 64 << 20
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(body, limit+1))
	if err != nil || n == 0 || n > limit {
		return Build{}, Unavailable
	}
	b.Digest = fmt.Sprintf("sha256:%x", h.Sum(nil))
	return b, nil
}

// Only the API request carries the installation token. Never forward it to codeload.
func (c *Client) archive(ctx context.Context, repo, rev string) (io.ReadCloser, error) {
	token, err := c.token(ctx, repo)
	if err != nil || token == "" {
		return nil, Unavailable
	}
	client := *c.HTTP
	client.CheckRedirect = noRedirect
	link, err := redirect(ctx, &client, token, repo, "/tarball/"+rev, false)
	if err != nil || !archiveURL(link, repo, rev) {
		return nil, Unavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if err != nil {
		return nil, Unavailable
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, Unavailable
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, Unavailable
	}
	return resp.Body, nil
}
