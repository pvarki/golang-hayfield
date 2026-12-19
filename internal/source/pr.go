package source

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const repoID = 1110870409
const prefix = "https://github.com/" + Repo + "/pull/"

var pullPath = regexp.MustCompile("^/" + Repo + "/pull/([1-9][0-9]{0,8})(/(files|commits))?/?$")
var receipt = regexp.MustCompile("^Preview run ([1-9][0-9]{0,17})$")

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
	label := "preview-pr-" + number + "-" + head
	var publication struct {
		Tag               string `json:"tag_name"`
		Body              string
		Draft, Prerelease bool
		Assets            []asset
	}
	if e = c.get(ctx, "/releases/tags/"+label, &publication); e != nil {
		return Build{}, e
	}
	match := receipt.FindStringSubmatch(strings.TrimSpace(publication.Body))
	if publication.Draft || !publication.Prerelease || publication.Tag != label || match == nil {
		return Build{}, Pending
	}
	// Release notes are editable. Verify against the protected publisher's
	// completed run and digest receipt rather than trusting the supplied run ID.
	runID, _ := strconv.ParseInt(match[1], 10, 64)
	var run struct {
		ID                      int64
		Title                   string `json:"display_title"`
		Branch                  string `json:"head_branch"`
		Event, Path, Conclusion string
	}
	path := "/actions/runs/" + match[1]
	if e = c.get(ctx, path, &run); e != nil {
		return Build{}, e
	}
	if run.ID != runID || run.Title != label || run.Branch != "main" || run.Event != "workflow_run" || run.Path != ".github/workflows/preview.yml" || run.Conclusion != "success" {
		return Build{}, Pending
	}
	b, e := selectAsset(Build{Source: name, SHA: head, Version: version(number, head), RunID: runID}, publication.Assets)
	if e != nil {
		return Build{}, e
	}
	var jobs struct {
		Jobs []struct{ Name, Conclusion string }
	}
	if e = c.get(ctx, path+"/jobs", &jobs); e != nil {
		return Build{}, e
	}
	for _, j := range jobs.Jobs {
		if j.Name == fmt.Sprintf("Published %d %s", b.AssetID, b.Digest) && j.Conclusion == "success" {
			return b, nil
		}
	}
	return Build{}, Pending
}
