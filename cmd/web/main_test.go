package main

import (
	"context"
	"database/sql"
	"github.com/pvarki/golang-limsakone/internal/source"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
func TestLoginAndOrigin(t *testing.T) {
	s := web{origin: "https://order.dev.pvarki.fi"}
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "Sign in with Google") {
		t.Fatal(w.Body.String())
	}
	r = httptest.NewRequest("POST", "/deploy", nil)
	r.Header.Set("Origin", "https://wrong.test")
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestLoginOnly(t *testing.T) {
	s := web{origin: "https://order.dev.pvarki.fi"}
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
	s := web{origin: "https://order.dev.pvarki.fi", resolve: func(context.Context, string) (source.Build, error) { return b, nil }}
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
		if !strings.Contains(body, "v"+b.Version) || strings.Contains(body, "/deploy") != enabled || strings.Contains(body, "/destroy") != enabled {
			t.Fatal(body)
		}
	}
}

func TestWorkspaceList(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, table := range []string{"sessions", "previews"} {
		if _, err = db.Exec("CREATE TEMP TABLE " + table + " (LIKE public." + table + " INCLUDING DEFAULTS)"); err != nil {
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
	if w.Code != 200 || !strings.Contains(body, "alice@opendefence.fi") || !strings.Contains(body, "Destroy prv-") {
		t.Fatal(body)
	}
}
