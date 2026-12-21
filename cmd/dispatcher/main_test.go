package main

import (
	"context"
	"database/sql"
	"github.com/pvarki/golang-hayfield/internal/job"
	"github.com/pvarki/golang-hayfield/internal/source"
	"github.com/pvarki/golang-hayfield/internal/store"
	"github.com/pvarki/golang-hayfield/internal/tfroot"
	"os"
	"strings"
	"testing"
	"time"
)

type cloud struct {
	started []job.Request
	pollErr error
}

func (c *cloud) Start(_ context.Context, q job.Request) (string, error) {
	c.started = append(c.started, q)
	return "deploy-abc", nil
}
func (c *cloud) Poll(_ context.Context, q job.Request, id string) (job.Execution, error) {
	start := time.Date(2026, 12, 20, 10, 18, 2, 0, time.UTC)
	end := start.Add(94 * time.Second)
	return job.Execution{Status: "Succeeded", StartTime: &start, EndTime: &end}, c.pollErr
}
func TestPostgresPreview(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	open := func(role string) *sql.DB {
		db, e := sql.Open("pgx", url)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { db.Close() })
		db.SetMaxOpenConns(1)
		if _, e = db.Exec("SET ROLE " + role); e != nil {
			t.Fatal(e)
		}
		return db
	}
	app := open("preview_web")
	workerDB := open("preview_dispatcher")
	admin := open("postgres")
	if _, e := app.Exec("SELECT request FROM operations"); e == nil {
		t.Fatal("web can read dispatches")
	}
	if _, e := workerDB.Exec("SELECT * FROM sessions"); e == nil {
		t.Fatal("worker can read sessions")
	}
	b := source.Build{Source: "main", SHA: strings.Repeat("a", 40), Version: "2026.12.6", Digest: "sha256:" + strings.Repeat("b", 64), RunID: 1, AssetID: 2}
	target := job.Target{JobID: "/subscriptions/" + job.Order + "/resourceGroups/rg-test/providers/Microsoft.App/jobs/deploy", Image: "arkidevcr-f5eggaemh3b7fva6.azurecr.io/test@" + b.Digest, RunnerID: job.Order}
	pin := "48@" + b.SHA
	files := tfroot.Files{"providers.tf": []byte("providers"), "variables.tf": []byte("vars"), "vm.tf": []byte("vm"), "vnet.tf": []byte("vnet")}
	terraform := func(_ context.Context, selected string) (tfroot.Files, error) {
		if selected != pin {
			t.Fatal(selected)
		}
		return files, nil
	}
	remote := &cloud{}
	w := worker{workerDB, target, func(context.Context, string) (source.Build, error) { return b, nil }, terraform, remote, func(_ context.Context, _ string, staging bool) bool { return staging }, func(context.Context) (string, string, error) { return strings.Repeat("a", 32), "public", nil }}
	if e := store.Submit(ctx, app, "alice", "alice@opendefence.fi", b, time.Date(2030, 1, 19, 23, 30, 0, 0, time.UTC), "", true, pin); e != nil {
		t.Fatal(e)
	}
	var id, pet string
	if e := app.QueryRow("SELECT id,pet_name FROM previews WHERE state!='Removed'").Scan(&id, &pet); e != nil {
		t.Fatal(e)
	}
	check := func(expected string) {
		t.Helper()
		if _, e := admin.Exec("UPDATE previews SET due=now() WHERE id=$1", id); e != nil {
			t.Fatal(e)
		}
		if e := w.step(ctx); e != nil {
			t.Fatal(e)
		}
		var state string
		if e := app.QueryRow("SELECT state FROM previews WHERE id=$1", id).Scan(&state); e != nil || state != expected {
			t.Fatalf("%s expected %s %v", state, expected, e)
		}
	}
	good := id
	if err := admin.QueryRow("INSERT INTO previews(owner_id,source,revision,digest,state) SELECT 'broken',source,revision,digest,'Removing' FROM previews WHERE id=$1 RETURNING id", good).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec("UPDATE previews SET due=now()+interval '1 hour' WHERE id=$1", good); err != nil {
		t.Fatal(err)
	}
	check("Blocked")
	id = good
	check("Creating")
	if _, err := app.Exec("INSERT INTO previews(owner_id,source,revision,digest,pet_name) SELECT 'other',source,revision,digest,pet_name FROM previews WHERE id=$1", id); err == nil {
		t.Fatal("duplicate name accepted")
	}
	check("Creating")
	check("Starting")
	check("Ready")
	var elapsed int
	if err := app.QueryRow("SELECT extract(epoch from vm_up_at-tf_started_at)::int FROM previews WHERE id=$1", id).Scan(&elapsed); err != nil || elapsed != 94 {
		t.Fatal(elapsed, err)
	}
	var version string
	if err := app.QueryRow("SELECT enrollment_version FROM previews WHERE id=$1", id).Scan(&version); err != nil || version != strings.Repeat("a", 32) || remote.started[0].EnrollmentKey != "public" {
		t.Fatal("missing enrollment binding", err)
	}
	if e := store.Stop(ctx, app, "bob@opendefence.fi", id); e != nil {
		t.Fatal(e)
	}
	saved := w
	w.target = job.Target{}
	w.resolve = nil
	w.terraform = nil
	if e := store.Stop(ctx, app, "alice@opendefence.fi", id); e != nil {
		t.Fatal(e)
	}
	var creator, actor string
	if err := app.QueryRow("SELECT owner_email,stop_requested_by FROM previews WHERE id=$1", id).Scan(&creator, &actor); err != nil || creator != "alice@opendefence.fi" || actor != "bob@opendefence.fi" {
		t.Fatal(creator, actor, err)
	}
	check("Removing")
	check("Removing")
	remote.pollErr = context.DeadlineExceeded
	check("Removing")
	remote.pollErr = job.Conflict
	check("Blocked")
	// Operator resumes the same operation after verifying the reservation.
	if _, err := admin.Exec("UPDATE previews SET state='Removing' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	remote.pollErr = nil
	check("Removed")
	if len(remote.started) != 2 || !remote.started[0].LEStaging || !remote.started[1].LEStaging || !job.ValidPet(pet) || remote.started[0].Host() != pet+".solution.dev.pvarki.fi" || remote.started[1].Host() != remote.started[0].Host() || remote.started[0].Expires != "2030-01-19" || remote.started[1].Expires != "2030-01-19" || remote.started[0].Key() != remote.started[1].Key() || !remote.started[1].RequireChanges || remote.started[0].Target != target || remote.started[1].Target != remote.started[0].Target {
		t.Fatal(remote.started)
	}

	for _, q := range remote.started {
		if q.InfraPin != pin || q.InfraDigest != files.Digest() || q.Files.Digest() != q.InfraDigest {
			t.Fatal("lost pinned Terraform files")
		}
	}
	if err := store.Submit(ctx, app, "alice", "alice@opendefence.fi", b, time.Now(), "", true, pin); err != nil {
		t.Fatal(err)
	}
	if err := app.QueryRow("SELECT id FROM previews WHERE state='Queued'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	w = saved
	w.terraform = func(context.Context, string) (tfroot.Files, error) { return nil, source.Changed }
	check("Removed")
	w.terraform = nil

	// Exceed both former quotas with the same owner and PR head.
	b = source.Build{Source: "https://github.com/" + source.Repo + "/pull/174", SHA: b.SHA, Version: "0.0.0-pr.174." + b.SHA, Digest: b.Digest, TIP: true}
	remote.started = nil
	w.allocate = func(context.Context) (string, string, error) { return strings.ReplaceAll(id, "-", ""), "public", nil }
	for range 11 {
		if err := store.Submit(ctx, app, "alice", "alice@opendefence.fi", b, time.Now().AddDate(0, 0, 1), "", true, ""); err != nil {
			t.Fatal(err)
		}
		if err := app.QueryRow("SELECT id FROM previews WHERE owner_id='alice' AND state='Queued'").Scan(&id); err != nil {
			t.Fatal(err)
		}
		check("Creating")
		check("Creating")
		check("Starting")
		check("Ready")
	}
	first, other := remote.started[0], remote.started[1]
	if first.InfraPin != "" || first.Files != nil || first.Target != target || first.Host() == other.Host() || first.Key() == other.Key() || first.Build != other.Build {
		t.Fatal("PR previews must have independent hosts and state for the same build")
	}
	id = first.ID
	if err := store.Stop(ctx, app, "alice@opendefence.fi", id); err != nil {
		t.Fatal(err)
	}
	check("Removing")
	check("Removing")
	check("Removed")
	var state string
	if err := app.QueryRow("SELECT state FROM previews WHERE id=$1", other.ID).Scan(&state); err != nil || state != "Ready" {
		t.Fatal(state, err)
	}
}
