package job

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/pvarki/golang-hayfield/internal/source"
	"github.com/pvarki/golang-hayfield/internal/tfroot"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeToken struct{}

func (fakeToken) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "test"}, nil
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func testRequest() Request {
	return Request{ID: Order, Target: Target{JobID: "/subscriptions/" + Order + "/resourceGroups/test/providers/Microsoft.App/jobs/deploy", Image: "arkidevcr-f5eggaemh3b7fva6.azurecr.io/test@sha256:" + strings.Repeat("a", 64), RunnerID: Solution}, Build: source.Build{Source: "main", SHA: strings.Repeat("a", 40), Digest: "sha256:" + strings.Repeat("b", 64), Version: "2026.12.6", AssetID: 2, RunID: 3}}
}

func TestLostStartClaimAndRecovery(t *testing.T) {
	for _, tip := range []bool{false, true} {
		testLostStart(t, tip)
	}
}
func testLostStart(t *testing.T, tip bool) {
	q := testRequest()
	asset := "https://release-assets.githubusercontent.com/example?sig=temporary"
	if tip {
		q.InfraPin = "48@" + q.Build.SHA
		q.Files = tfroot.Files{"providers.tf": []byte("provider"), "variables.tf": []byte("vars"), "vm.tf": []byte("vm"), "vnet.tf": []byte("network")}
		q.InfraDigest = q.Files.Digest()
		q.Build.Source = "https://github.com/" + source.Repo + "/pull/174"
		q.Build.Version = "0.0.0-pr.174." + q.Build.SHA
		q.Build.TIP = true
		q.Build.AssetID, q.Build.RunID = 0, 0
		asset = "https://codeload.github.com/" + source.Repo + "/legacy.tar.gz/" + q.Build.SHA + "?token=temporary"
	}
	var blob string
	posts := 0
	status := "Running"
	template := q.Template()

	a := Azure{AssetURL: func(context.Context, Request) (string, error) { return asset, nil }, cred: fakeToken{}, http: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		code := 200
		body := ""
		switch {
		case r.Method == "POST":
			posts++
			return nil, errors.New("response lost")
		case r.Method == "PUT":
			if r.Header.Get("If-None-Match") == "*" && blob != "" {
				code = 409
			} else {
				if blob != "" && r.Header.Get("If-Match") != "etag" {
					t.Fatal("missing condition")
				}
				raw, _ := io.ReadAll(r.Body)
				blob = string(raw)
				code = 201
			}
		case r.URL.String() == ledgerURL(q):
			body = blob
			if blob == "" {
				code = 404
			}
		default:
			b, _ := json.Marshal(map[string]any{"name": "deploy-123", "properties": map[string]any{"status": status, "startTime": "2026-12-20T10:18:02Z", "endTime": "2026-12-20T10:19:36Z", "template": template}})
			body = string(b)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Etag": {"etag"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	ctx := t.Context()
	if _, e := a.Start(ctx, q); e == nil {
		t.Fatal("expected ambiguous response")
	}
	if id, e := a.Start(ctx, q); id != "" || e != nil {
		t.Fatal(id, e)
	}
	status = "Succeeded"
	if _, e := a.Poll(ctx, q, "deploy-123"); !errors.Is(e, Conflict) {
		t.Fatal("unclaimed success")
	}
	status = "Running"
	var runner Request
	if err := json.Unmarshal([]byte(template.Containers[0].Env[0].Value), &runner); err != nil || runner.Files != nil || runner.Hash() != q.Hash() {
		t.Fatal("invalid job template", err)
	}
	if tip {
		var changed record
		if err := json.Unmarshal([]byte(blob), &changed); err != nil {
			t.Fatal(err)
		}
		changed.Files["vm.tf"] = []byte("tampered")
		valid := blob
		raw, _ := json.Marshal(changed)
		blob = string(raw)
		if _, err := a.Claim(ctx, runner, "deploy-123"); !errors.Is(err, Conflict) {
			t.Fatal("claimed modified files", err)
		}
		blob = valid
	}
	if inputs, e := a.Claim(ctx, runner, "deploy-123"); e != nil || inputs.URL != asset || inputs.Files.Digest() != q.InfraDigest || strings.Contains(blob, "temporary") || strings.Contains(blob, "vm.tf") {
		t.Fatal(e)
	}
	if _, e := a.Claim(ctx, q, "deploy-123"); !errors.Is(e, Conflict) {
		t.Fatal("duplicate claim")
	}
	if id, e := a.Start(ctx, q); id != "deploy-123" || e != nil || posts != 1 {
		t.Fatal(id, e, posts)
	}
	status = "Succeeded"
	if s, e := a.Poll(ctx, q, "deploy-123"); s.Status != status || s.StartTime == nil || s.EndTime == nil || e != nil {
		t.Fatal(s, e)
	}
	template.Containers[0].Image = "other"
	if _, e := a.Poll(ctx, q, "deploy-123"); !errors.Is(e, Conflict) {
		t.Fatal("wrong image accepted")
	}
}

func TestDestroyDoesNotRequestAsset(t *testing.T) {
	q := testRequest()
	q.Destroy = true
	posted := false
	a := Azure{cred: fakeToken{}, http: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		code := 404
		switch r.Method {
		case "PUT":
			data, _ := io.ReadAll(r.Body)
			if strings.Contains(string(data), "URL") {
				t.Fatal("destroy contains URL")
			}
			code = 201
		case "POST":
			posted = true
			return nil, errors.New("response lost")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	if _, err := a.Start(t.Context(), q); err == nil || !posted {
		t.Fatal("destroy did not reach job start without GitHub", err)
	}
}

func TestEnrollmentRequestBinding(t *testing.T) {
	q := testRequest()
	old := q.Hash()
	if strings.Contains(q.Template().Containers[0].Env[0].Value, "EnrollmentKey") {
		t.Fatal("changed the legacy request format")
	}
	q.EnrollmentKey = "public-key"
	if q.Hash() == old || !strings.Contains(q.Template().Containers[0].Env[0].Value, "public-key") {
		t.Fatal("missing public key in immutable request")
	}
}

func TestPetNameCompatibility(t *testing.T) {
	q := testRequest()
	if !q.Valid() || q.Name() != "prv-a20cc10def06" || strings.Contains(q.Template().Containers[0].Env[0].Value, "PetName") {
		t.Fatal("legacy preview changed")
	}
	legacy := q
	q.PetName = "happy-goat"
	if !q.Valid() || q.Name() != "happy-goat" || q.Hash() == legacy.Hash() || q.Key() != legacy.Key() || q.Operation() != legacy.Operation() {
		t.Fatal("name must bind the job without moving state")
	}
	for _, bad := range []string{"happy-kid", "prv-abc", "bad.name", "happy-goat.example", "/goat", "Happy-Goat", "a-b-c", "a-" + strings.Repeat("b", 16)} {
		q.PetName = bad
		if q.Valid() {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestInstanceZone(t *testing.T) {
	q := testRequest()
	q.PetName = "frank-stallion"
	if !q.Valid() || q.Host() != "frank-stallion.preview.solution.dev.pvarki.fi" || strings.Contains(q.Template().Containers[0].Env[0].Value, "DNSZone") {
		t.Fatal("old preview changed")
	}
	legacy := q.Hash()
	q.DNSZone = Zone
	if !q.Valid() || q.Host() != "frank-stallion.solution.dev.pvarki.fi" || q.Hash() == legacy {
		t.Fatal("new preview missing zone")
	}
	q.DNSZone = "example.org"
	if q.Valid() {
		t.Fatal("untrusted zone")
	}
}
