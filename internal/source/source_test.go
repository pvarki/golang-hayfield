package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSources(t *testing.T) {
	for _, s := range []string{"http://github.com/" + Repo + "/pull/1", prefix + "0", prefix + "1/../../2", "https://github.com@other.test/" + Repo + "/pull/3", "https://github.com/pvarki/terraform-k8s-deployment/pull/48", prefix + "1%2Ffiles", "main;run"} {
		if _, e := Canonical(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if n, e := Canonical(prefix + "174/files?x=3#abc"); e != nil || n != prefix+"174" {
		t.Fatal(n, e)
	}
}
func TestResolve(t *testing.T) {
	head := strings.Repeat("a", 40)
	digest := "sha256:" + strings.Repeat("b", 64)
	label := "preview-pr-174-" + head
	asset := func(v string) string {
		return fmt.Sprintf(`[{"name":"online-zarf-package-opendefence-cloud-amd64-%s.tar.zst","id":123,"digest":"%s","uploader":{"login":"github-actions[bot]"}}]`, v, digest)
	}
	routes := map[string]string{
		"/git/ref/heads/main": fmt.Sprintf(`{"object":{"sha":"%s"}}`, head),
		"/actions/workflows/release.yml/runs?head_sha=" + head: fmt.Sprintf(`{"workflow_runs":[{"id":84,"head_sha":"%s","head_branch":"v2026.12.6","event":"workflow_dispatch","path":".github/workflows/release.yml","conclusion":"success"}]}`, head),
		"/git/ref/tags/v2026.12.6":                             fmt.Sprintf(`{"object":{"type":"commit","sha":"%s"}}`, head),
		"/releases/tags/v2026.12.6":                            fmt.Sprintf(`{"tag_name":"v2026.12.6","assets":%s}`, asset("2026.12.6")),
		"/pulls/174":                                           fmt.Sprintf(`{"number":174,"state":"open","head":{"repo":{"id":1110870409},"sha":"%s"},"base":{"repo":{"id":1110870409}}}`, head),
		"/releases/tags/" + label:                              fmt.Sprintf(`{"tag_name":"%s","body":"Preview run 85","prerelease":true,"assets":%s}`, label, asset(version("174", head))),
		"/actions/runs/85":                                     fmt.Sprintf(`{"id":85,"display_title":"%s","head_branch":"main","path":".github/workflows/preview.yml","event":"workflow_run","conclusion":"success"}`, label),
		"/actions/runs/85/jobs":                                fmt.Sprintf(`{"jobs":[{"name":"Published 123 %s","conclusion":"success"}]}`, digest),
	}
	c := Client{Token: func(context.Context) (string, error) { return "test", nil }, HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" {
			t.Fatal(r.URL.Host)
		}
		body, ok := routes[strings.TrimPrefix(r.URL.RequestURI(), "/repos/"+Repo)]
		code := 200
		if !ok {
			code = 404
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	ctx := t.Context()
	main, e := c.Resolve(ctx, "main")
	if e != nil || main.RunID != 84 || main.Digest != digest {
		t.Fatal(main, e)
	}
	pr, e := c.Resolve(ctx, prefix+"174")
	if e != nil || pr.RunID != 85 || pr.Signer() == main.Signer() {
		t.Fatal(pr, e)
	}
	routes["/actions/runs/85/jobs"] = strings.ReplaceAll(routes["/actions/runs/85/jobs"], "123", "999")
	if _, e = c.Resolve(ctx, pr.Source); !errors.Is(e, Pending) {
		t.Fatal("wrong receipt accepted")
	}
	routes["/pulls/174"] = strings.Replace(routes["/pulls/174"], "1110870409", "2", 1)
	if _, e = c.Resolve(ctx, pr.Source); e == nil || errors.Is(e, Pending) {
		t.Fatal("fork accepted")
	}
	routes["/git/ref/tags/v2026.12.6"] = strings.Replace(routes["/git/ref/tags/v2026.12.6"], head, "other", 1)
	if _, e = c.Resolve(ctx, "main"); !errors.Is(e, Pending) {
		t.Fatal("moved tag accepted")
	}
}
