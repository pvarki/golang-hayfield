package enrollment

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
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
	"github.com/google/uuid"
	"github.com/pvarki/golang-hayfield/internal/job"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestEnrollment(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	version := strings.Repeat("a", 32)
	kid := azkeys.ID("https://kv-limsakone-dev.vault.azure.net/keys/limsakone-rmapi/" + version)
	typ := azkeys.KeyTypeRSA
	jwk := &azkeys.JSONWebKey{KID: &kid, Kty: &typ, E: []byte{1, 0, 1}, N: key.N.Bytes()}
	v, b64, err := publicKey(jwk)
	if err != nil || v != version {
		t.Fatal(v, err)
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	block, _ := pem.Decode(raw)
	if err != nil || block == nil || block.Type != "PUBLIC KEY" {
		t.Fatal("expected base64 SPKI PEM")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil || !key.PublicKey.Equal(pub) {
		t.Fatal("wrong public key")
	}
	typ = azkeys.KeyTypeEC
	if _, _, err = publicKey(jwk); err == nil {
		t.Fatal("accepted EC")
	}
	sign := Signer(func(ctx context.Context, ver string, d [32]byte) ([]byte, error) {
		if ver != version {
			t.Fatal(ver)
		}
		return rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, d[:])
	})
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Host != "happy-goat."+job.Zone {
			t.Fatal(r.URL)
		}
		data, _ := io.ReadAll(r.Body)
		var body string
		switch r.URL.Path {
		case "/api/v1/token/jwt/exchange":
			var input struct{ JWT string }
			if json.Unmarshal(data, &input) != nil || r.Header.Get("Authorization") != "" {
				t.Fatal("bad exchange")
			}
			p := strings.Split(input.JWT, ".")
			if len(p) != 3 {
				t.Fatal("bad JWT")
			}
			h := sha256.Sum256([]byte(p[0] + "." + p[1]))
			decode := base64.RawURLEncoding.DecodeString
			sig, _ := decode(p[2])
			if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, h[:], sig) != nil {
				t.Fatal("bad signature")
			}
			header, _ := decode(p[0])
			payload, _ := decode(p[1])
			var c struct {
				Iss, Nonce string
				Exp, Iat   int64
				Admin      bool `json:"anon_admin_session"`
			}
			if string(header) != `{"alg":"RS256","typ":"JWT"}` || json.Unmarshal(payload, &c) != nil || !c.Admin || c.Iss != "hayfield.dev.pvarki.fi" || c.Exp-c.Iat != 300 || uuid.Validate(c.Nonce) != nil {
				t.Fatal("bad claims")
			}
			body = `{"jwt":"local-token"}`
		case "/api/v1/token/code/generate":
			if calls != 2 || r.Header.Get("Authorization") != "Bearer local-token" || string(data) != `{"claims":{"anon_admin_session":true}}` {
				t.Fatal("bad code request")
			}
			body = `{"code":"ABC123XYZ789"}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if code, err := sign.Code(t.Context(), "happy-goat."+job.Zone, version, "hayfield.dev.pvarki.fi", false); err != nil || code != "ABC123XYZ789" || calls != 2 {
		t.Fatal("exchange failed", err)
	}
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "happy-goat."+job.Zone {
			t.Fatal("followed redirect")
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: http.NoBody}, nil
	})
	if _, err := sign.Code(t.Context(), "happy-goat."+job.Zone, version, "hayfield.dev.pvarki.fi", false); err == nil {
		t.Fatal("accepted redirect")
	}
}
