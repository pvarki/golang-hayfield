package main

import (
	"net/http/httptest"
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
