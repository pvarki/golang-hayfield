package enrollment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pvarki/golang-limsakone/internal/job"
)

var legacyName = regexp.MustCompile("^prv-[0-9a-f]{12}$")
var codeFormat = regexp.MustCompile("^[A-Z0-9]{12}$")

type Signer func(context.Context, string, [sha256.Size]byte) ([]byte, error)

func (sign Signer) Code(ctx context.Context, host, version, issuer string, staging bool) (string, error) {
	name, zone, _ := strings.Cut(host, ".")
	if (zone != job.Zone && zone != job.LegacyZone) || (!job.ValidPet(name) && !(zone == job.LegacyZone && legacyName.MatchString(name))) || !versionID.MatchString(version) {
		return "", invalid
	}
	client, err := PreviewClient(staging, 8*time.Second)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString
	now := time.Now()
	claims, err := json.Marshal(map[string]any{"iss": issuer, "nonce": uuid.NewString(), "anon_admin_session": true, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()})
	if err != nil {
		return "", err
	}
	msg := enc([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc(claims)
	sig, err := sign(ctx, version, sha256.Sum256([]byte(msg)))
	if err != nil {
		return "", err
	}
	base := "https://" + host + "/api/v1/token/"
	jwt := msg + "." + enc(sig)
	var exchanged struct{ JWT string }
	if !post(ctx, client, base+"jwt/exchange", "", map[string]string{"jwt": jwt}, &exchanged) || exchanged.JWT == "" {
		return "", invalid
	}
	var result struct{ Code string }
	if !post(ctx, client, base+"code/generate", exchanged.JWT, map[string]any{"claims": map[string]bool{"anon_admin_session": true}}, &result) || !codeFormat.MatchString(result.Code) {
		return "", invalid
	}
	return result.Code, nil
}

func post(ctx context.Context, client *http.Client, endpoint, bearer string, payload, output any) bool {
	data, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	return err == nil && len(b) <= 16384 && json.Unmarshal(b, output) == nil
}
