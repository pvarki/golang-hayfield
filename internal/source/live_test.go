package source

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveArchive(t *testing.T) {
	token := os.Getenv("HAYFIELD_TEST_GITHUB_TOKEN")
	if token == "" {
		t.Skip("opt-in read-only GitHub test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := Client{HTTP: &http.Client{}, Token: func(context.Context) (string, error) { return token, nil }}
	b, e := c.Resolve(ctx, "main")
	if e != nil {
		t.Fatal(e)
	}
	url, e := b.DownloadURL(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	r, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal("download unavailable")
	}
	defer r.Body.Close()
	h := sha256.New()
	if _, e = io.Copy(h, io.LimitReader(r.Body, 32<<20)); e != nil || fmt.Sprintf("sha256:%x", h.Sum(nil)) != b.Digest {
		t.Fatal("archive mismatch")
	}
}

func TestLiveTerraformPR(t *testing.T) {
	token := os.Getenv("HAYFIELD_TEST_GITHUB_TOKEN")
	pin := os.Getenv("HAYFIELD_TEST_TERRAFORM_PIN")
	if token == "" || pin == "" {
		t.Skip("opt-in read-only Terraform PR test")
	}
	c := Client{HTTP: &http.Client{Timeout: 15 * time.Second, CheckRedirect: noRedirect}, TerraformToken: func(context.Context) (string, error) { return token, nil }}
	prs, err := c.TerraformPRs(t.Context())
	if err != nil || prs[pin] == "" {
		t.Fatal("PR not listed", err)
	}
	files, err := c.TerraformFiles(t.Context(), pin)
	if err != nil || !files.Valid() {
		t.Fatal("cannot read PR files", err)
	}
}
