package main

import (
	"context"
	"database/sql"
	"github.com/pvarki/golang-hayfield/internal/source"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWorkspace(t *testing.T) {
	u := account{"123", "test@opendefence.fi", true, domain}
	if !u.allowed() {
		t.Fatal("workspace rejected")
	}
	u.Domain = ""
	if u.allowed() {
		t.Fatal("accepted email suffix alone")
	}
	u.Domain = domain
	u.Verified = false
	if u.allowed() {
		t.Fatal("unverified account")
	}
}
func TestDevRedirect(t *testing.T) {
	h := (web{origin: devOrigin}).handler()
	for _, tc := range []struct {
		method, target string
		status         int
	}{
		{"GET", "https://order.dev.pvarki.fi/", 302},
		{"HEAD", "https://ORDER.dev.pvarki.fi:443/login", 302},
		{"GET", "https://order.dev.pvarki.fi/oidc/callback?code=private", 302},
		{"GET", "https://order.dev.pvarki.fi/healthz", 204},
		{"POST", "https://order.dev.pvarki.fi/logout", 403},
		{"GET", devOrigin + "/", 200},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
		if w.Code != tc.status || (tc.status == 302 && w.Header().Get("Location") != devOrigin+"/") {
			t.Errorf("%s %s: got %d %q", tc.method, tc.target, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestReadinessRejectsInvalidReports(t *testing.T) {
	h := (web{origin: devOrigin}).handler()
	for _, tc := range []struct {
		auth, body string
		want       int
	}{
		{"", "{}", 403},
		{"Bearer ABCDEFGHIJKLMNOPQRSTUVWXYZ", `{"missing-namespace":"` + time.Now().Format(time.RFC3339) + `"}`, 400},
		{"Bearer ABCDEFGHIJKLMNOPQRSTUVWXYZ", `{"ns/api":"2000-01-01T00:00:00Z"}`, 400},
	} {
		r := httptest.NewRequest("PUT", "/readiness/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", strings.NewReader(tc.body))
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatal(w.Code, tc.want)
		}
	}
}

func TestLoginAndOrigin(t *testing.T) {
	s := web{origin: "https://hayfield.dev.pvarki.fi"}
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "Sign in with Google") || !strings.Contains(w.Body.String(), "Hayfield") || !strings.Contains(w.Body.String(), `href="/hayfield.css"`) {
		t.Fatal(w.Body.String())
	}
	if got := w.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("portal Referrer-Policy = %q", got)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "style-src 'self'") {
		t.Fatal("portal must allow its own stylesheet")
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/hayfield.css", nil))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") || !strings.Contains(w.Body.String(), "color-scheme: dark") {
		t.Fatal("dark stylesheet unavailable")
	}
	for _, origin := range []string{"", "null", "https://wrong.test", s.origin} {
		r = httptest.NewRequest("POST", "/logout", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w = httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		want := "Invalid origin"
		if origin == s.origin {
			want = "Sign in with"
		}
		if w.Code != http.StatusForbidden || !strings.HasPrefix(w.Body.String(), want) {
			t.Errorf("origin %q: got %d %q", origin, w.Code, w.Body.String())
		}
	}
}

func TestLoginOnly(t *testing.T) {
	s := web{origin: "https://hayfield.dev.pvarki.fi"}
	for _, path := range []string{"/deploy", "/resolve", "/destroy"} {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Origin", s.origin)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != 404 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	if err := page.Execute(w, view{LoginOnly: true, Email: "user@opendefence.fi"}); err != nil || !strings.Contains(w.Body.String(), "Sign out") || strings.Contains(w.Body.String(), "/resolve") {
		t.Fatal("unexpected signed-in page", err)
	}
}

func TestReadOnlyResolution(t *testing.T) {
	b := source.Build{SHA: strings.Repeat("a", 40), Version: "2026.12.6"}
	s := web{origin: "https://hayfield.dev.pvarki.fi", resolve: func(context.Context, string) (source.Build, error) { return b, nil }}
	for _, enabled := range []bool{false, true} {
		s.deployEnabled = enabled
		for _, path := range []string{"/deploy", "/destroy", "/resolve"} {
			r := httptest.NewRequest("POST", path, nil)
			r.Header.Set("Origin", s.origin)
			w := httptest.NewRecorder()
			s.handler().ServeHTTP(w, r)
			want := 404
			if enabled || path == "/resolve" {
				want = 403
			}
			if w.Code != want {
				t.Errorf("%s returned %d, want %d", path, w.Code, want)
			}
		}
		w := httptest.NewRecorder()
		if err := page.Execute(w, view{DeployEnabled: enabled, Email: "user@opendefence.fi", Main: &b, Build: &b, Items: []item{{State: "Ready"}}}); err != nil {
			t.Fatal(err)
		}
		body := w.Body.String()
		if (strings.Count(body, `name="le_staging" value="1" checked`) == 2) != enabled || (strings.Count(body, `name="days"`) == 2) != enabled || !strings.Contains(body, "v"+b.Version) || strings.Contains(body, "/deploy") != enabled || strings.Contains(body, "/destroy") != enabled {
			t.Fatal(body)
		}
	}
}

func TestWorkspaceList(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, table := range []string{"sessions", "previews"} {
		if _, err = db.Exec("CREATE TEMP TABLE " + table + " (LIKE public." + table + " INCLUDING ALL)"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("INSERT INTO sessions VALUES($1,'bob','bob@opendefence.fi',now()+interval '1 hour')", key("bob-session")); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO previews(owner_id,owner_email,source,revision,digest) VALUES('alice','alice@opendefence.fi','main',$1,$2)", strings.Repeat("a", 40), "sha256:"+strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	s := web{db: db, deployEnabled: true, resolve: func(context.Context, string) (source.Build, error) { return source.Build{}, source.Pending }}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "alice@opendefence.fi") || !strings.Contains(body, "Destroy prv-") || strings.Contains(body, "First successful RMAPI check") || strings.Contains(body, "Kubernetes readiness") {
		t.Fatal(body)
	}

	for _, tc := range []struct {
		state   string
		minutes int
		overdue bool
	}{
		{"Starting", 24, false}, {"Starting", 26, true}, {"Ready", 26, false},
	} {
		if _, err = db.Exec(`UPDATE previews SET state=$1,tf_started_at='2026-01-01 02:00:00+02',
 vm_up_at=now()-make_interval(mins=>$2),
 k8s_first_ready_at=jsonb_build_object('app/api', now()-make_interval(mins=>$2)+interval '45 seconds'),
 service_first_healthy_at=jsonb_build_object(
   'api', now()-make_interval(mins=>$2)+interval '83 seconds',
   'db<1>', now()-make_interval(mins=>$2)+interval '9 seconds')
 WHERE owner_id='alice'`, tc.state, tc.minutes); err != nil {
			t.Fatal(err)
		}
		w = httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		body = w.Body.String()
		if !strings.Contains(body, `<details class="readiness">`) || !strings.Contains(body, "app/api 45s") {
			t.Fatal(tc, body)
		}
		if !strings.Contains(body, "First successful RMAPI check") || !strings.Contains(body, "api 1m23s") || !strings.Contains(body, "db&lt;1&gt; 9s") {
			t.Fatal(tc, body)
		}
		if !strings.Contains(body, "Terraform job started 2026-01-01 00:00:00 UTC") || !strings.Contains(body, "VM provisioned") || strings.Contains(body, "more than 25 minutes") != tc.overdue {
			t.Fatal(tc, body)
		}
	}

	b := source.Build{Source: "main", SHA: strings.Repeat("a", 40), Version: "2026.12.6", Digest: "sha256:" + strings.Repeat("b", 64), RunID: 1, AssetID: 2}
	s.origin = "https://hayfield.dev.pvarki.fi"
	s.resolve = func(context.Context, string) (source.Build, error) { return b, nil }
	r = httptest.NewRequest("POST", "/deploy", strings.NewReader("source=main&sha=stale&days=7"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", s.origin)
	r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	body = w.Body.String()
	if !strings.Contains(body, source.Changed.Error()) || !strings.Contains(body, `id="main" checked`) ||
		!strings.Contains(body, `value="7"`) || strings.Contains(body, `value="1" checked`) || strings.Contains(body, "Deploy PR") {
		t.Fatal("stale main must keep the selection and options for review", body)
	}
	for _, tc := range []struct {
		days, comment []string
		want          int
	}{
		{[]string{"-1"}, nil, 400},
		{[]string{"7", "8"}, nil, 400},
		{nil, []string{"one", "two"}, 400},
		{nil, []string{strings.Repeat("x", 301)}, 400},
		{[]string{"7"}, []string{"  Demo\r\n<script>alert(1)</script>  "}, 303},
	} {
		form := url.Values{"source": {"main"}, "sha": {b.SHA}, "digest": {b.Digest}, "le_staging": {"1"}, "days": tc.days, "comment": tc.comment}
		r = httptest.NewRequest("POST", "/deploy", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", s.origin)
		r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
		w = httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `<textarea name="comment" rows="3"`) || !strings.Contains(body, "Demo\n&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("missing comment field or escaped multiline comment", body)
	}
	var days int
	if err = db.QueryRow("SELECT expires_on-(created AT TIME ZONE 'UTC')::date FROM previews WHERE owner_id='bob' AND le_staging AND dns_zone='solution.dev.pvarki.fi'").Scan(&days); err != nil || days != 7 {
		t.Fatal(days, err)
	}
	// An unchecked box is absent from the submitted form.
	form := url.Values{"source": {"main"}, "sha": {b.SHA}, "digest": {b.Digest}}
	r = httptest.NewRequest("POST", "/deploy", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", s.origin)
	r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	var count, staging int
	if err = db.QueryRow("SELECT count(*), count(*) FILTER (WHERE le_staging) FROM previews WHERE owner_id='bob' AND state='Queued'").Scan(&count, &staging); err != nil || count != 2 || staging != 1 || w.Code != 303 {
		t.Fatal(w.Code, count, staging, err)
	}
	version := strings.Repeat("a", 32)
	var id string
	if err = db.QueryRow("UPDATE previews SET state='Ready', enrollment_version=$1, pet_name='happy-goat' WHERE owner_id='alice' RETURNING id", version).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"id=bad", "id=" + id + "&id=" + id} {
		r := httptest.NewRequest("POST", "/destroy", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", s.origin)
		r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
	target := "happy-goat.preview.solution.dev.pvarki.fi"
	calls := 0
	s.issue = func(_ context.Context, got, v, issuer string, staging bool) (string, error) {
		calls++
		if staging || got != target || v != version || issuer != "hayfield.dev.pvarki.fi" {
			t.Fatal("wrong enrollment target")
		}
		return "ABC123XYZ789", nil
	}
	enroll := func(want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/enroll", strings.NewReader("id="+id))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", s.origin)
		r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "https://"+target+"/login?code=ABC123XYZ789") != (want == 200) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	enroll(403)
	for _, tc := range []struct {
		update string
		status int
	}{
		{"owner_id='bob',source='test',state='Starting'", 403}, {"state='Ready',stop=true", 403}, {"stop=false", 200}, {"enrollment_version=NULL", 403},
	} {
		if _, err = db.Exec("UPDATE previews SET "+tc.update+" WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		enroll(tc.status)
	}
	target = "happy-goat.solution.dev.pvarki.fi"
	if _, err = db.Exec("UPDATE previews SET dns_zone='solution.dev.pvarki.fi',enrollment_version=$1 WHERE id=$2", version, id); err != nil {
		t.Fatal(err)
	}
	enroll(200)
	if calls != 2 {
		t.Fatal(calls)
	}
	if _, err = db.Exec("INSERT INTO previews(owner_id,source,revision,digest) SELECT 'owner'||i,'main',$1,$2 FROM generate_series(1,100) i", b.SHA, b.Digest); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: session, Value: "bob-session"})
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "Destroy happy-goat") || strings.Count(w.Body.String(), "Destroy prv-") != 100 {
		t.Fatal("workspace list omitted previews")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestExpiryDate(t *testing.T) {
	now := time.Date(2028, 2, 29, 1, 0, 0, 0, time.FixedZone("EET", 7200))
	for raw, want := range map[string]string{"": "2028-03-29", "1": "2028-02-29", "7": "2028-03-06", "0": "", "-1": "", "2.5": "", "abc": "", "999999999999999": ""} {
		d, ok := expiryDate(now, raw)
		if ok != (want != "") || ok && d.Format(time.DateOnly) != want {
			t.Errorf("%q: %v %v", raw, d, ok)
		}
	}
}

func TestPRCommentOnRevisionChange(t *testing.T) {
	var body strings.Builder
	pr := "https://github.com/" + source.Repo + "/pull/176"
	v := view{Email: "bob@opendefence.fi", DeployEnabled: true, Input: pr, Build: &source.Build{Source: pr, TIP: true}, Comment: "Test PR\nSecond line"}
	if err := page.Execute(&body, v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.String(), `<textarea name="comment" rows="3"`) || !strings.Contains(body.String(), v.Comment+"</textarea>") {
		t.Fatal("missing PR comment")
	}
	for _, want := range []string{`id="pr" checked`, `href="` + pr + `"`, "PR #176", "Deploy PR", `name="le_staging" value="1" checked`} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
