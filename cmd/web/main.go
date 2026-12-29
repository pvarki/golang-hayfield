package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/pvarki/golang-hayfield/internal/enrollment"
	"github.com/pvarki/golang-hayfield/internal/job"
	"github.com/pvarki/golang-hayfield/internal/source"
	"github.com/pvarki/golang-hayfield/internal/store"
	"golang.org/x/oauth2"
)

const domain = "opendefence.fi"
const devOrigin = "https://hayfield.dev.pvarki.fi"
const session = "__Host-preview"
const attempt = "__Host-login"

//go:embed expiry.js hayfield.css
var assets embed.FS

//go:embed index.html
var html string
var page = template.Must(template.New("portal").Funcs(template.FuncMap{
	"prNumber": func(input string) string {
		if n, ok := strings.CutPrefix(input, "https://github.com/"+source.Repo+"/pull/"); ok {
			return n
		}
		return ""
	},
}).Parse(html))

type web struct {
	deployEnabled bool
	issue         func(context.Context, string, string, string, bool) (string, error)
	db            *sql.DB
	auth          oauth2.Config
	verifier      *oidc.IDTokenVerifier
	resolve       func(context.Context, string) (source.Build, error)
	origin        string
}
type account struct {
	Subject  string `json:"sub"`
	Email    string `json:"email"`
	Verified bool   `json:"email_verified"`
	Domain   string `json:"hd"`
}

func (u account) allowed() bool {
	return u.Subject != "" && u.Verified && u.Domain == domain && u.Email != ""
}
func random() string      { return base64.RawURLEncoding.EncodeToString(randomBytes()) }
func key(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }
func cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: seconds})
}
func unavailable(w http.ResponseWriter) { http.Error(w, "Service unavailable", 503) }
func denied(w http.ResponseWriter) {
	http.Error(w, "Sign in with your opendefence.fi Workspace account.", 403)
}
func (s web) login(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier := random(), random(), oauth2.GenerateVerifier()
	_, e := s.db.ExecContext(r.Context(), "INSERT INTO login_attempts VALUES($1,$2,$3,now()+interval '10 minutes')", key(state), nonce, verifier)
	if e != nil {
		unavailable(w)
		return
	}
	cookie(w, attempt, state, 600)
	http.Redirect(w, r, s.auth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("hd", domain)), 303)
}
func (s web) callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, e := r.Cookie(attempt)
	cookie(w, attempt, "", -1)
	if e != nil || c.Value == "" || r.URL.Query().Get("state") != c.Value {
		denied(w)
		return
	}
	var nonce, verifier string
	if s.db.QueryRowContext(ctx, "DELETE FROM login_attempts WHERE token=$1 AND expires>now() RETURNING nonce,verifier", key(c.Value)).Scan(&nonce, &verifier) != nil {
		denied(w)
		return
	}
	token, e := s.auth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(verifier))
	if e != nil {
		denied(w)
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, e := s.verifier.Verify(ctx, raw)
	var user account
	if e != nil || id.Nonce != nonce || id.Claims(&user) != nil || !user.allowed() {
		denied(w)
		return
	}
	sid := random()
	_, e = s.db.ExecContext(ctx, "INSERT INTO sessions VALUES($1,$2,$3,now()+interval '8 hours')", key(sid), user.Subject, user.Email)
	if e != nil {
		unavailable(w)
		return
	}
	cookie(w, session, sid, 28800)
	http.Redirect(w, r, "/", 303)
}

func expiryDate(now time.Time, raw string) (time.Time, bool) {
	days := 30
	if raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n < 1 || n > 366*10000 {
			return time.Time{}, false
		}
		days = int(n)
	}
	d := now.UTC().AddDate(0, 0, days)
	return d, d.Year() <= 9999
}

type item struct {
	ServiceStartup, K8sStartup                                        map[string]time.Duration
	TFStarted, VMUp                                                   string
	ServiceTimeout                                                    bool
	Expires, Comment                                                  string
	CanEnroll, Staging                                                bool
	ID, Name, Owner, StoppedBy, Source, Revision, State, Message, URL string
	Stop                                                              bool
}

type view struct {
	Days, Comment       string
	Production          bool
	Code, Link          string
	DeployEnabled       bool
	LoginOnly           bool
	Email, Error, Input string
	Main, Build         *source.Build
	MainError           string
	Items               []item
}

func (s web) portal(w http.ResponseWriter, r *http.Request) {
	// no-referrer turns the Origin of browser form POSTs into null.
	w.Header().Set("Referrer-Policy", "same-origin")
	ctx := r.Context()
	c, e := r.Cookie(session)
	var owner string
	v := view{DeployEnabled: s.deployEnabled}
	if e == nil {
		e = s.db.QueryRowContext(ctx, "SELECT subject,email FROM sessions WHERE token=$1 AND expires>now()", key(c.Value)).Scan(&owner, &v.Email)
		if e != nil && e != sql.ErrNoRows {
			unavailable(w)
			return
		}
	}
	if e != nil {
		if r.Method == "POST" {
			denied(w)
			return
		}
		page.Execute(w, view{})
		return
	}
	if r.Method == "POST" {
		if r.ParseForm() != nil {
			http.Error(w, "Invalid input", 400)
			return
		}
		switch r.URL.Path {
		case "/logout":
			if _, e = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token=$1", key(c.Value)); e != nil {
				unavailable(w)
				return
			}
			cookie(w, session, "", -1)
		case "/enroll", "/destroy":
			if len(r.PostForm) != 1 || len(r.PostForm["id"]) != 1 || !job.ValidID(r.PostForm.Get("id")) {
				http.Error(w, "Invalid submission", 400)
				return
			}
			if r.URL.Path == "/destroy" {
				if e = store.Stop(ctx, s.db, v.Email, r.PostForm.Get("id")); e != nil {
					unavailable(w)
					return
				}
				break
			}
			var id, version, pet, zone string
			var staging bool
			err := s.db.QueryRowContext(ctx, `SELECT id,enrollment_version,le_staging,coalesce(pet_name,''),coalesce(dns_zone,'') FROM previews WHERE id::text=$1 AND owner_id=$2 AND state='Ready' AND NOT stop AND enrollment_version IS NOT NULL`, r.PostForm.Get("id"), owner).Scan(&id, &version, &staging, &pet, &zone)
			if err == sql.ErrNoRows {
				http.Error(w, "Enrollment unavailable", 403)
				return
			}
			if err != nil {
				unavailable(w)
				return
			}
			origin, _ := url.Parse(s.origin)
			host := (job.Request{ID: id, PetName: pet, DNSZone: zone}).Host()
			code, err := s.issue(ctx, host, version, origin.Hostname(), staging)
			if err != nil {
				http.Error(w, "Could not generate an admin code. Check preview health and retry.", 502)
				return
			}
			log.Printf("admin code issued for preview %s to owner %s", id, owner)
			v.Code = code
			v.Link = "https://" + host + "/login?code=" + url.QueryEscape(code)
			w.Header().Set("Referrer-Policy", "no-referrer")
			if err := page.Execute(w, v); err != nil {
				log.Print("render failed")
			}
			return
		case "/resolve", "/deploy":
			for field, values := range r.PostForm {
				option := r.URL.Path == "/deploy" && (field == "le_staging" || field == "days" || field == "comment")
				if len(values) != 1 || (!option && field != "source" && field != "sha" && field != "digest") {
					http.Error(w, "Invalid submission", 400)
					return
				}
			}
			v.Comment = strings.TrimSpace(strings.ReplaceAll(r.PostForm.Get("comment"), "\r\n", "\n"))
			if !utf8.ValidString(v.Comment) || strings.ContainsRune(v.Comment, 0) || utf8.RuneCountInString(v.Comment) > 300 {
				http.Error(w, "Enter a comment of up to 300 characters.", 400)
				return
			}
			v.Production = r.URL.Path == "/deploy" && !r.PostForm.Has("le_staging")
			if r.PostForm.Has("le_staging") && r.PostForm.Get("le_staging") != "1" {
				http.Error(w, "Invalid Let's Encrypt environment", 400)
				return
			}
			v.Days = r.PostForm.Get("days")
			expires, valid := expiryDate(time.Now(), v.Days)
			if !valid {
				http.Error(w, "Days must be a positive whole number yielding a date by 9999-12-31.", 400)
				return
			}
			v.Input = r.PostForm.Get("source")
			b, err := s.resolve(ctx, v.Input)
			switch {
			case err != nil:
				v.Error = err.Error()
			case r.URL.Path == "/resolve":
				v.Build = &b
			case r.PostForm.Get("sha") != b.SHA || r.PostForm.Get("digest") != b.Digest:
				v.Error = source.Changed.Error()
				if b.Source == "main" {
					v.Main = &b
				} else {
					v.Build = &b
				}
			default:
				if e = store.Submit(ctx, s.db, owner, v.Email, b, expires, v.Comment, !v.Production); e != nil {
					unavailable(w)
					return
				}
			}
		}
		if v.Error == "" && v.Build == nil {
			http.Redirect(w, r, "/", 303)
			return
		}
	}
	if s.resolve == nil {
		v.LoginOnly = true
		if err := page.Execute(w, v); err != nil {
			log.Print("render failed")
		}
		return
	}
	if r.Method == "GET" {
		b, err := s.resolve(ctx, "main")
		if err != nil {
			v.MainError = err.Error()
		} else {
			v.Main = &b
		}
	}
	rows, e := s.db.QueryContext(ctx, `SELECT id,source,left(revision,10),state,message,stop,
 coalesce(owner_email,'Unknown creator'),coalesce(stop_requested_by,''),coalesce(to_char(expires_on,'YYYY-MM-DD'),''), owner_id=$1 AND enrollment_version IS NOT NULL, coalesce(pet_name,''),coalesce(dns_zone,''),comment,le_staging,
 coalesce(to_char(tf_started_at AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS'),''),
 vm_up_at, service_first_healthy_at, k8s_first_ready_at,
 state='Starting' AND NOT stop AND vm_up_at IS NOT NULL AND vm_up_at < now() - interval '25 minutes'
 FROM previews
 WHERE state!='Removed' OR (owner_id=$1 AND message!='')
 ORDER BY state='Removed',state='Queued',created DESC`, owner)
	if e != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var i item
		var zone string
		var vmUp *time.Time
		var raw, k8s []byte
		if rows.Scan(&i.ID, &i.Source, &i.Revision, &i.State, &i.Message, &i.Stop, &i.Owner, &i.StoppedBy, &i.Expires, &i.CanEnroll, &i.Name, &zone, &i.Comment, &i.Staging, &i.TFStarted, &vmUp, &raw, &k8s, &i.ServiceTimeout) != nil {
			unavailable(w)
			return
		}
		if vmUp != nil {
			i.VMUp = vmUp.UTC().Format(time.DateTime)
			i.ServiceStartup, e = startupTimes(raw, *vmUp)
			if e == nil {
				i.K8sStartup, e = startupTimes(k8s, *vmUp)
			}
			if e != nil {
				unavailable(w)
				return
			}
		}
		q := job.Request{ID: i.ID, PetName: i.Name, DNSZone: zone}
		i.Name = q.Name()
		i.CanEnroll = i.CanEnroll && s.issue != nil && i.State == "Ready" && !i.Stop
		if i.State == "Ready" && !i.Stop {
			i.URL = "https://" + q.Host()
		}
		v.Items = append(v.Items, i)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	if e = page.Execute(w, v); e != nil {
		log.Print("render failed")
	}
}
func startupTimes(raw []byte, vmUp time.Time) (map[string]time.Duration, error) {
	var times map[string]time.Time
	if err := json.Unmarshal(raw, &times); err != nil {
		return nil, err
	}
	elapsed := make(map[string]time.Duration, len(times))
	for name, at := range times {
		elapsed[name] = at.Sub(vmUp).Round(time.Second)
	}
	return elapsed, nil
}

var serviceName = regexp.MustCompile(`^[a-z0-9-]{1,63}/[a-z0-9-]{1,63}$`)

func (s web) readiness(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) < 26 || len(token) > 128 || !job.ValidID(id) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var times map[string]time.Time
	if err != nil || json.Unmarshal(raw, &times) != nil || len(times) == 0 || len(times) > 512 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	now := time.Now()
	for name, at := range times {
		if !serviceName.MatchString(name) || at.Before(now.Add(-24*time.Hour)) || at.After(now.Add(time.Minute)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	var saved bool
	if err := s.db.QueryRowContext(r.Context(), "SELECT report_readiness($1,$2,$3)", id, token, times).Scan(&saved); err != nil {
		unavailable(w)
		return
	}
	if !saved {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s web) handler() http.Handler {
	mux := http.NewServeMux()
	static := http.FileServerFS(assets)
	mux.Handle("GET /hayfield.css", static)
	mux.Handle("GET /expiry.js", static)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("PUT /readiness/{id}", s.readiness)
	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("GET /oidc/callback", s.callback)
	mux.HandleFunc("GET /{$}", s.portal)
	mux.HandleFunc("POST /logout", s.portal)
	if s.resolve != nil {
		mux.HandleFunc("POST /resolve", s.portal)
		if s.deployEnabled {
			if s.issue != nil {
				mux.HandleFunc("POST /enroll", s.portal)
			}
			mux.HandleFunc("POST /deploy", s.portal)
			mux.HandleFunc("POST /destroy", s.portal)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		// Start sign-in on the host that owns the callback cookie. Never forward codes or POST bodies.
		if s.origin == devOrigin && strings.EqualFold(strings.TrimSuffix(r.Host, ":443"), "order.dev.pvarki.fi") && r.URL.Path != "/healthz" {
			if r.Method == "GET" || r.Method == "HEAD" {
				http.Redirect(w, r, devOrigin+"/", http.StatusFound)
			} else {
				http.Error(w, "Invalid origin", http.StatusForbidden)
			}
			return
		}
		if r.Method == "POST" && r.Header.Get("Origin") != s.origin {
			http.Error(w, "Invalid origin", 403)
			return
		}
		limit := int64(4096)
		if r.Method == "PUT" {
			limit = 96 << 10
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}
func main() {
	origin := os.Getenv("PUBLIC_ORIGIN")
	if origin == "" {
		origin = devOrigin
	}
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" || origin != "https://"+u.Host {
		log.Fatal("PUBLIC_ORIGIN must be an HTTPS origin")
	}
	db, e := store.Open()
	if e != nil {
		log.Fatal("database unavailable")
	}
	defer db.Close()

	provider, e := oidc.NewProvider(context.Background(), "https://accounts.google.com")
	if e != nil {
		log.Fatal("Google discovery failed")
	}
	auth := oauth2.Config{ClientID: os.Getenv("GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"), Endpoint: provider.Endpoint(), RedirectURL: origin + "/oidc/callback", Scopes: []string{oidc.ScopeOpenID, "email"}}
	if auth.ClientID == "" || auth.ClientSecret == "" {
		log.Fatal("Google OAuth client required")
	}
	s := web{db: db, auth: auth, verifier: provider.Verifier(&oidc.Config{ClientID: auth.ClientID}), origin: origin}
	if os.Getenv("LOGIN_ONLY") != "true" {
		gh, err := source.New()
		if err != nil {
			log.Fatal(err)
		}
		s.resolve = gh.Resolve
		s.deployEnabled = os.Getenv("DEPLOY_ENABLED") == "true"
		if s.deployEnabled {
			vault, err := enrollment.New(os.Getenv("AZURE_CLIENT_ID"))
			if err != nil {
				log.Fatal("invalid enrollment vault configuration")
			}
			s.issue = enrollment.Signer(vault.Sign).Code
		}
		if !s.deployEnabled {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				b, err := s.resolve(ctx, "main")
				if err != nil {
					log.Printf("main resolution: %v", err)
					return
				}
				log.Printf("resolved main %s v%s run=%d asset=%d %s", b.SHA, b.Version, b.RunID, b.AssetID, b.Digest)
			}()
		}
	}
	go func() {
		for {
			for _, q := range []string{"DELETE FROM login_attempts WHERE expires<=now()", "DELETE FROM sessions WHERE expires<=now()"} {
				db.Exec(q)
			}
			time.Sleep(time.Hour)
		}
	}()
	srv := http.Server{Addr: ":8080", Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
func randomBytes() []byte { b := make([]byte, 32); rand.Read(b); return b }
