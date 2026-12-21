package source

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pvarki/golang-hayfield/internal/tfroot"
)

const TerraformRepo = "pvarki/terraform-k8s-deployment"
const terraformID = 984850492

var pinPattern = regexp.MustCompile(`^[1-9][0-9]{0,8}@[0-9a-f]{40}$`)

func ValidPin(pin string) bool { return pinPattern.MatchString(pin) }

func (pr pullRequest) terraformPin() string {
	if !pr.sameRepo(terraformID) || pr.Head.Ref == "" {
		return ""
	}
	return strconv.Itoa(pr.Number) + "@" + pr.Head.SHA
}

// TerraformPRs lists open repository branches, including drafts.
func (c *Client) TerraformPRs(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	for page := 1; ; page++ {
		var prs []pullRequest
		path := fmt.Sprintf("/pulls?state=open&per_page=50&page=%d", page)
		if err := c.getRepo(ctx, TerraformRepo, path, &prs); err != nil {
			return nil, Unavailable
		}
		for _, pr := range prs {
			if pin := pr.terraformPin(); ValidPin(pin) {
				out[pin] = fmt.Sprintf("#%d · %.10s · %s", pr.Number, pr.Head.SHA, pr.Title)
			}
		}
		if len(prs) < 50 {
			return out, nil
		}
	}
}

// TerraformFiles independently verifies the selected head before snapshotting it.
func (c *Client) TerraformFiles(ctx context.Context, pin string) (tfroot.Files, error) {
	if !ValidPin(pin) {
		return nil, Changed
	}
	number, rev, _ := strings.Cut(pin, "@")
	var pr pullRequest
	err := c.getRepo(ctx, TerraformRepo, "/pulls/"+number, &pr)
	if errors.Is(err, Pending) {
		return nil, Changed
	}
	if err != nil {
		return nil, err
	}
	if pr.terraformPin() != pin {
		return nil, Changed
	}
	body, err := c.archive(ctx, TerraformRepo, rev)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	gz, err := gzip.NewReader(body)
	if err != nil {
		return nil, Unavailable
	}
	defer func() { _ = gz.Close() }()
	files, err := tfroot.Read(gz)
	if err != nil {
		return nil, tfroot.ErrRoot
	}
	return files, nil
}
