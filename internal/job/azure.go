package job

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/pvarki/golang-hayfield/internal/tfroot"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"
)

const arm = "https://management.azure.com"
const api = "?api-version=2026-07-01"
const storage = "https://storage.azure.com"

var Conflict = errors.New("execution or reservation mismatch")

type Azure struct {
	AssetURL func(context.Context, Request) (string, error)
	cred     azcore.TokenCredential
	http     *http.Client
}

func New(id string) (*Azure, error) {
	if !ValidID(id) {
		return nil, errors.New("managed identity client ID required")
	}
	cred, e := azidentity.NewManagedIdentityCredential(&azidentity.ManagedIdentityCredentialOptions{ID: azidentity.ClientID(id)})
	return &Azure{cred: cred, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, e
}
func (a *Azure) Token(ctx context.Context, resource string) (azcore.AccessToken, error) {
	return a.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{resource + "/.default"}})
}
func (a *Azure) call(ctx context.Context, method, url string, data any, etag string) (*http.Response, error) {
	var body io.Reader
	if data != nil {
		buf, e := json.Marshal(data)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(buf)
	}
	req, e := http.NewRequestWithContext(ctx, method, url, body)
	if e != nil {
		return nil, e
	}
	scope := arm
	if !strings.HasPrefix(url, arm+"/") {
		scope = storage
		req.Header.Set("x-ms-version", "2023-11-03")
		req.Header.Set("x-ms-date", time.Now().UTC().Format(http.TimeFormat))
		if method == "PUT" {
			req.Header.Set("x-ms-blob-type", "BlockBlob")
			if etag == "*" {
				req.Header.Set("If-None-Match", "*")
			} else if etag != "" {
				req.Header.Set("If-Match", etag)
			} else {
				return nil, Conflict
			}
		}
	}
	t, e := a.Token(ctx, scope)
	if e != nil {
		return nil, errors.New("managed identity token unavailable")
	}
	req.Header.Set("Authorization", "Bearer "+t.Token)
	req.Header.Set("Content-Type", "application/json")
	r, e := a.http.Do(req)
	if e != nil {
		return nil, errors.New("Azure request failed")
	}
	return r, nil
}

type Inputs struct {
	URL   string       `json:",omitempty"`
	Files tfroot.Files `json:",omitempty"`
}

type record struct {
	Inputs
	Digest, Run string
	Claimed     bool
}

func ledgerURL(q Request) string {
	return "https://" + Account + ".blob.core.windows.net/" + Ledger + "/preview/v1/" + q.Operation() + ".json"
}

var missing = errors.New("missing reservation")

func (a *Azure) read(ctx context.Context, q Request) (record, string, error) {
	r, e := a.call(ctx, "GET", ledgerURL(q), nil, "")
	if e != nil {
		return record{}, "", e
	}
	defer r.Body.Close()
	var v record
	if r.StatusCode == 404 {
		return v, "", missing
	}
	if r.StatusCode != 200 {
		return v, "", fmt.Errorf("read ledger: %d", r.StatusCode)
	}
	tag := r.Header.Get("ETag")
	if tag == "" || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&v) != nil {
		return record{}, "", errors.New("incomplete ledger response")
	}
	if v.Digest != q.Hash() || v.Claimed && v.Run == "" {
		return v, "", Conflict
	}
	return v, tag, nil
}
func (a *Azure) write(ctx context.Context, q Request, v record, tag string) (bool, error) {
	r, e := a.call(ctx, "PUT", ledgerURL(q), v, tag)
	if e != nil {
		return false, e
	}
	defer r.Body.Close()
	if r.StatusCode == 201 {
		return true, nil
	}
	if r.StatusCode == 412 || r.StatusCode == 409 {
		return false, nil
	}
	return false, fmt.Errorf("write ledger: %d", r.StatusCode)
}

type Execution struct {
	Status             string
	StartTime, EndTime *time.Time
}

func (a *Azure) execution(ctx context.Context, q Request, id string) (Execution, error) {
	job := q.JobID[strings.LastIndex(q.JobID, "/")+1:]
	if !strings.HasPrefix(id, job+"-") || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return Execution{}, Conflict
	}
	r, e := a.call(ctx, "GET", arm+q.JobID+"/executions/"+id+api, nil, "")
	if e != nil {
		return Execution{}, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return Execution{}, fmt.Errorf("read execution: %d", r.StatusCode)
	}
	var run struct {
		Name       string
		Properties struct {
			Execution
			Template Template
		}
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&run) != nil {
		return Execution{}, errors.New("incomplete execution response")
	}
	if run.Name != id {
		return Execution{}, Conflict
	}
	got, want := run.Properties.Template, q.Template()
	if len(got.Containers) != 1 || len(got.Init) > 0 {
		return Execution{}, Conflict
	}
	got.Init = nil
	for _, t := range []Template{got, want} {
		env := t.Containers[0].Env
		sort.Slice(env, func(i, j int) bool { return env[i].Name < env[j].Name })
	}
	if !reflect.DeepEqual(got, want) {
		return Execution{}, Conflict
	}
	return run.Properties.Execution, nil
}

// Start consumes a single permanent POST permission. On an ambiguous response
// the runner can bind itself. Never issue another start for that operation.
func (a *Azure) Start(ctx context.Context, q Request) (string, error) {
	if !q.Valid() || !q.matchesFiles(q.Files) {
		return "", Conflict
	}
	v, _, e := a.read(ctx, q)
	if !errors.Is(e, missing) {
		return v.Run, e
	}
	next := record{Digest: q.Hash(), Inputs: Inputs{Files: q.Files}}
	if !q.Destroy {
		if a.AssetURL == nil {
			return "", Conflict
		}
		next.URL, e = a.AssetURL(ctx, q)
		if e != nil {
			return "", e
		}
	}
	ok, e := a.write(ctx, q, next, "*")
	if e != nil {
		return "", e
	}
	if ok {
		r, e := a.call(ctx, "POST", arm+q.JobID+"/start"+api, q.Template(), "")
		if e != nil {
			return "", e
		}
		defer r.Body.Close()
		if r.StatusCode < 200 || r.StatusCode >= 300 {
			return "", fmt.Errorf("start requires reconciliation: %d", r.StatusCode)
		}
		var result struct{ Name string }
		if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&result) == nil && result.Name != "" {
			if _, e = a.execution(ctx, q, result.Name); e != nil {
				return result.Name, e
			}
			if e = a.bind(ctx, q, result.Name, nil); e != nil {
				return result.Name, e
			}
		}
	}
	v, _, e = a.read(ctx, q)
	return v.Run, e
}
func (a *Azure) bind(ctx context.Context, q Request, id string, inputs *Inputs) error {
	claim := inputs != nil
	for range 3 {
		v, tag, e := a.read(ctx, q)
		if e != nil {
			return e
		}
		if v.Run != "" && v.Run != id || claim && v.Claimed {
			return Conflict
		}
		if !claim && v.Run == id {
			return nil
		}
		v.Run = id
		v.Claimed = claim
		if claim {
			if !q.matchesFiles(v.Files) || (!q.Destroy && !q.Build.AcceptsURL(v.URL)) || (q.Destroy && v.URL != "") {
				return Conflict
			}
			*inputs = v.Inputs
			v.Inputs = Inputs{}
		}
		ok, e := a.write(ctx, q, v, tag)
		if e != nil {
			return e
		}
		if ok {
			return nil
		}
	}
	return errors.New("ledger changed during binding")
}
func (a *Azure) Claim(ctx context.Context, q Request, id string) (Inputs, error) {
	if !q.Valid() {
		return Inputs{}, Conflict
	}
	run, e := a.execution(ctx, q, id)
	if e != nil {
		return Inputs{}, e
	}
	if run.Status != "Running" && run.Status != "Processing" {
		return Inputs{}, Conflict
	}
	var inputs Inputs
	if err := a.bind(ctx, q, id, &inputs); err != nil {
		return Inputs{}, err
	}
	return inputs, nil
}
func (a *Azure) Poll(ctx context.Context, q Request, id string) (Execution, error) {
	if !q.Valid() {
		return Execution{}, Conflict
	}
	run, e := a.execution(ctx, q, id)
	if e != nil {
		return Execution{}, e
	}
	if e = a.bind(ctx, q, id, nil); e != nil {
		return Execution{}, e
	}
	if run.Status == "Succeeded" {
		v, _, e := a.read(ctx, q)
		if e != nil {
			return Execution{}, e
		}
		if !v.Claimed || v.Run != id {
			return Execution{}, Conflict
		}
	}
	return run, nil
}
