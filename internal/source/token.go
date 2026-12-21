package source

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Use separate installation credentials for the web app and dispatcher.
func appToken(repository string) (func(context.Context) (string, error), error) {
	id, err := strconv.ParseInt(os.Getenv("GITHUB_APP_ID"), 10, 64)
	installation, e := strconv.ParseInt(os.Getenv("GITHUB_INSTALLATION_ID"), 10, 64)
	block, _ := pem.Decode([]byte(os.Getenv("GITHUB_APP_KEY")))
	if err != nil || e != nil || id <= 0 || installation <= 0 || block == nil {
		return nil, errors.New("configure GITHUB_APP_ID, GITHUB_INSTALLATION_ID and GITHUB_APP_KEY")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		k, _ := x509.ParsePKCS8PrivateKey(block.Bytes)
		key, _ = k.(*rsa.PrivateKey)
	}
	if key == nil {
		return nil, errors.New("expected RSA app key")
	}
	_, name, _ := strings.Cut(repository, "/")
	permissions := map[string]string{"contents": "read", "pull_requests": "read"}
	if repository == Repo {
		permissions["actions"] = "read"
	}
	scope, _ := json.Marshal(map[string]any{"repositories": []string{name}, "permissions": permissions})
	var mu sync.Mutex
	var saved struct {
		Token   string
		Expires time.Time `json:"expires_at"`
	}
	return func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if now.Add(time.Minute).Before(saved.Expires) {
			return saved.Token, nil
		}
		enc := base64.RawURLEncoding.EncodeToString
		msg := enc([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc([]byte(fmt.Sprintf(`{"iss":%d,"iat":%d,"exp":%d}`, id, now.Unix()-60, now.Unix()+480)))
		hash := sha256.Sum256([]byte(msg))
		sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
		if e != nil {
			return "", e
		}
		// #nosec G704 -- The only interpolated URL field is a positive int64 installation ID.
		req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("https://api.github.com/app/installations/%d/access_tokens", installation), strings.NewReader(string(scope)))
		req.Header.Set("Authorization", "Bearer "+msg+"."+enc(sig))
		req.Header.Set("Content-Type", "application/json")
		// #nosec G704 -- The GitHub API host is fixed and redirects are disabled.
		r, e := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if e != nil {
			return "", e
		}
		defer r.Body.Close()
		saved.Token = ""
		if r.StatusCode != 201 || json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&saved) != nil || saved.Token == "" {
			saved.Expires = time.Time{}
			return "", Unavailable
		}
		return saved.Token, nil
	}, nil
}
