package source

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTerraformPRs(t *testing.T) {
	head := strings.Repeat("a", 40)
	pin := "48@" + head
	same := fmt.Sprintf(`{"number":48,"state":"open","draft":true,"title":"Test","base":{"repo":{"id":984850492}},"head":{"repo":{"id":984850492},"ref":"test","sha":"%s"}}`, head)
	fork := strings.Replace(same, `"head":{"repo":{"id":984850492}`, `"head":{"repo":{"id":2}`, 1)
	closed := strings.Replace(same, "open", "closed", 1)
	wrongBase := strings.Replace(same, "984850492", "2", 1)
	deleted := strings.Replace(same, `"ref":"test"`, `"ref":""`, 1)
	missing := strings.Replace(same, `"head":{"repo":{"id":984850492}`, `"head":{"repo":null`, 1)
	var data bytes.Buffer
	gzipWriter := gzip.NewWriter(&data)
	archive := tar.NewWriter(gzipWriter)
	for _, file := range []string{"main.tf", "providers.tf", "variables.tf", "vm.tf", "vnet.tf", "talos.tf", "nested/other.tf", "userdata.tf", "outputs.tf"} {
		if err := archive.WriteHeader(&tar.Header{Name: "checkout/" + file, Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	selected := same
	downloads := 0
	link := "https://codeload.github.com/" + TerraformRepo + "/legacy.tar.gz/" + head + "?token=temp"
	c := Client{TerraformToken: func(context.Context) (string, error) { return "terraform", nil }, HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == link {
			if r.Header.Get("Authorization") != "" {
				t.Fatal("token forwarded to codeload")
			}
			downloads++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data.Bytes()))}, nil
		}
		if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer terraform" {
			t.Fatal("wrong API request")
		}
		var body string
		switch strings.TrimPrefix(r.URL.RequestURI(), "/repos/"+TerraformRepo) {
		case "/pulls?state=open&per_page=50&page=1":
			body = "[" + selected + "]"
		case "/pulls/48":
			body = selected
		case "/tarball/" + head:
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {link}}, Body: http.NoBody}, nil
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	ctx := t.Context()
	prs, err := c.TerraformPRs(ctx)
	if err != nil || prs[pin] == "" {
		t.Fatal("draft not selectable", err)
	}
	files, err := c.TerraformFiles(ctx, pin)
	if err != nil || len(files) != 5 || string(files["talos.tf"]) != "x" {
		t.Fatal(files, err)
	}
	for _, invalid := range []string{fork, closed, wrongBase, deleted, missing} {
		selected = invalid
		prs, err = c.TerraformPRs(ctx)
		if err != nil || len(prs) != 0 {
			t.Fatal("listed ineligible PR", prs, err)
		}
		if _, err = c.TerraformFiles(ctx, pin); !errors.Is(err, Changed) {
			t.Fatal("dispatched ineligible PR", err)
		}
	}
	selected = same
	for _, bad := range []string{"48@" + strings.Repeat("b", 40), "../48@" + head, "48@main", "0@" + head} {
		if _, err = c.TerraformFiles(ctx, bad); !errors.Is(err, Changed) {
			t.Fatal("dispatched stale or malformed pin", bad, err)
		}
	}
	if downloads != 1 {
		t.Fatal("unexpected archive download")
	}
}
