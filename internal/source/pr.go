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
func (c *Client) preview(ctx context.Context, name string) (Build, error) {
	number := strings.TrimPrefix(name, prefix)
	var pr struct {
		Number     int
		State      string
		Base, Head struct {
			SHA  string
			Repo struct{ ID int64 }
		}
	}
	e := c.get(ctx, "/pulls/"+number, &pr)
	if errors.Is(e, Pending) {
		return Build{}, errors.New("Pull request not found")
	}
	if e != nil {
		return Build{}, e
	}
	if strconv.Itoa(pr.Number) != number || pr.State != "open" || pr.Base.Repo.ID != repoID || pr.Head.Repo.ID != repoID || !sha.MatchString(pr.Head.SHA) {
		return Build{}, errors.New("Only open, same-repository platform PRs can deploy")
	}
	head := pr.Head.SHA
	b := Build{Source: name, SHA: head, Version: version(number, head), TIP: true}
	token, err := c.Token(ctx)
	if err != nil {
		return Build{}, Unavailable
	}
	client := *c.HTTP
	client.CheckRedirect = noRedirect
	link, err := b.downloadURL(ctx, token, &client)
	if err != nil {
		return Build{}, err
	}
	// Hash exactly what the VM will download. Never send GitHub credentials to codeload.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return Build{}, Unavailable
	}
	r, err := client.Do(req)
	if err != nil {
		return Build{}, Unavailable
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return Build{}, Unavailable
	}
	const limit = 64 << 20
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r.Body, limit+1))
	if err != nil || n == 0 || n > limit {
		return Build{}, Unavailable
	}
	b.Digest = fmt.Sprintf("sha256:%x", h.Sum(nil))
	return b, nil
}
