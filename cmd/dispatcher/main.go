package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/pvarki/golang-hayfield/internal/enrollment"
	"github.com/pvarki/golang-hayfield/internal/job"
	"github.com/pvarki/golang-hayfield/internal/source"
	"github.com/pvarki/golang-hayfield/internal/store"
	"github.com/pvarki/golang-hayfield/internal/tfroot"
)

type executor interface {
	Start(context.Context, job.Request) (string, error)
	Poll(context.Context, job.Request, string) (job.Execution, error)
}
type worker struct {
	db        *sql.DB
	target    job.Target
	resolve   func(context.Context, string) (source.Build, error)
	terraform func(context.Context, string) (tfroot.Files, error)
	azure     executor
	health    func(context.Context, string, bool) bool
	allocate  func(context.Context) (string, string, error)
}

func healthy(ctx context.Context, name string, staging bool) bool {
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+name+"/api/v1/healthcheck/services", nil)
	client, err := enrollment.PreviewClient(staging, 6*time.Second)
	if err != nil {
		return false
	}
	r, e := client.Do(req)
	if e != nil {
		return false
	}
	defer r.Body.Close()
	var h struct {
		OK       bool `json:"all_ok"`
		Products map[string]bool
	}
	if r.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, r.Body, 65536)).Decode(&h) != nil || !h.OK || len(h.Products) == 0 {
		return false
	}
	for _, ok := range h.Products {
		if !ok {
			return false
		}
	}
	return true
}

// A short row lock serializes each workspace. The blob survives transaction
// rollback and prevents a second start if the worker dies during POST.
func (w worker) step(ctx context.Context) error {
	tx, e := w.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var id, input, sha, digest, state, expires, pet, zone, infra string
	var stop, deployed, staging bool
	e = tx.QueryRowContext(ctx, `SELECT id,source,revision,digest,state,stop,deployed,coalesce(to_char(expires_on,'YYYY-MM-DD'),''),coalesce(pet_name,''),coalesce(dns_zone,''),le_staging,coalesce(infra_pin,'') FROM previews
 WHERE due<=now() AND (state IN ('Queued','Creating','Starting','Removing') OR (stop AND state IN ('Ready','Failed')))
 ORDER BY due,created LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &input, &sha, &digest, &state, &stop, &deployed, &expires, &pet, &zone, &staging, &infra)
	if e != nil {
		return e
	}
	var execution job.Execution
	save := func(next, msg string, delay int) error {
		if _, e := tx.ExecContext(ctx, `UPDATE previews SET state=$2,message=$3,due=clock_timestamp()+make_interval(secs=>$4),deployed=$5,
 tf_started_at=CASE WHEN state='Creating' THEN coalesce(tf_started_at,$6) ELSE tf_started_at END,
 vm_up_at=CASE WHEN state='Creating' AND $2='Starting' THEN coalesce($7,clock_timestamp()) ELSE vm_up_at END
 WHERE id=$1`, id, next, msg, delay, deployed, execution.StartTime, execution.EndTime); e != nil {
			return e
		}
		if next != state {
			log.Printf("preview %s %s -> %s", id, state, next)
		}
		return tx.Commit()
	}
	if state == "Queued" {
		if stop {
			return save("Removed", "", 0)
		}
		var files tfroot.Files
		if infra != "" {
			files, e = w.terraform(ctx, infra)
			if errors.Is(e, source.Unavailable) {
				return save(state, "Terraform PR unavailable. Retrying.", 30)
			}
			if errors.Is(e, tfroot.ErrRoot) {
				return save("Removed", e.Error(), 0)
			}
			if e != nil || !files.Valid() {
				return save("Removed", "Terraform PR closed, changed or from a fork. Choose another revision.", 0)
			}
		}
		b, e := w.resolve(ctx, input)
		if e != nil {
			if errors.Is(e, source.Unavailable) {
				return save(state, "GitHub unavailable. Retrying.", 30)
			}
			return save("Removed", "Build unavailable. Resolve again.", 0)
		}
		if !b.Valid() || b.Source != input || b.SHA != sha || b.Digest != digest {
			return save("Removed", source.Changed.Error(), 0)
		}
		version, public, err := w.allocate(ctx)
		if err != nil || public == "" || version == "" {
			return save(state, "Enrollment key unavailable. Retrying.", 60)
		}
		if _, e = tx.ExecContext(ctx, "UPDATE previews SET enrollment_version=$2 WHERE id=$1", id, version); e != nil {
			return e
		}
		q := job.Request{Target: w.target, InfraPin: infra, InfraDigest: files.Digest(), Files: files, Build: b, ID: id, Expires: expires, LEStaging: staging, EnrollmentKey: public, PetName: pet, DNSZone: zone}
		if !q.Valid() {
			return job.Conflict
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO operations(preview,destroy,request) VALUES($1,false,$2)", id, q); e != nil {
			return e
		}
		return save("Creating", "", 0)
	}
	var raw []byte
	var run string
	destroy := state == "Removing"
	if e = tx.QueryRowContext(ctx, "SELECT request,execution FROM operations WHERE preview=$1 AND destroy=$2", id, destroy).Scan(&raw, &run); errors.Is(e, sql.ErrNoRows) {
		return save("Blocked", "Missing saved operation. Contact an operator.", 0)
	}
	if e != nil {
		return e
	}
	var q job.Request
	if json.Unmarshal(raw, &q) != nil || !q.Valid() || q.InfraPin != infra || q.Files.Digest() != q.InfraDigest || q.ID != id || q.PetName != pet || q.DNSZone != zone || q.LEStaging != staging || q.Expires != expires || q.Destroy != destroy || q.Build.SHA != sha || q.Build.Digest != digest || q.Build.Source != input {
		return save("Blocked", "Saved request mismatch", 0)
	}
	if stop && !destroy && state != "Creating" {
		q.Destroy = true
		q.RequireChanges = deployed
		if _, e = tx.ExecContext(ctx, "INSERT INTO operations(preview,destroy,request) VALUES($1,true,$2)", id, q); e != nil {
			return e
		}
		return save("Removing", "", 0)
	}
	if state == "Starting" {
		if w.health(ctx, q.Host(), staging) {
			return save("Ready", "", 0)
		}
		return save(state, "Waiting for services", 20)
	}
	if run == "" {
		run, e = w.azure.Start(ctx, q)
		if run != "" && !errors.Is(e, job.Conflict) {
			if _, err := tx.ExecContext(ctx, "UPDATE operations SET execution=$3 WHERE preview=$1 AND destroy=$2", id, destroy, run); err != nil {
				return err
			}
		}
	} else {
		execution, e = w.azure.Poll(ctx, q, run)
	}
	if errors.Is(e, job.Conflict) {
		return save("Blocked", "Azure execution or reservation mismatch. Contact an operator.", 0)
	}
	if e != nil || run == "" {
		log.Printf("reconciling %s: %v", q.Operation(), e)
		return save(state, "Checking Azure execution. Do not resubmit.", 30)
	}
	status := execution.Status
	switch status {
	case "Succeeded", "Failed", "Stopped":
		if _, e = tx.ExecContext(ctx, "UPDATE operations SET result=$3 WHERE preview=$1 AND destroy=$2", id, destroy, status); e != nil {
			return e
		}
		if status != "Succeeded" {
			if destroy {
				return save("Blocked", "Removal needs operator reconciliation", 0)
			}
			return save("Failed", "Creation failed. Remove to clean up.", 0)
		}
		if destroy {
			return save("Removed", "", 0)
		}
		deployed = true
		return save("Starting", "", 0)
	default:
		return save(state, "", 10)
	}
}
func main() {
	db, e := store.Open()
	if e != nil {
		log.Fatal("database unavailable")
	}
	defer db.Close()
	gh, e := source.New()
	if e != nil {
		log.Fatal(e)
	}
	target := job.Target{JobID: os.Getenv("JOB_ID"), Image: os.Getenv("RUNNER_IMAGE"), RunnerID: os.Getenv("RUNNER_CLIENT_ID")}
	id := os.Getenv("AZURE_CLIENT_ID")
	if !target.Valid() || id == target.RunnerID {
		log.Fatal("invalid job target or identity")
	}
	a, e := job.New(id)
	if e != nil {
		log.Fatal(e)
	}
	a.AssetURL = func(ctx context.Context, q job.Request) (string, error) {
		token, err := gh.Token(ctx)
		if err != nil {
			return "", source.Unavailable
		}
		return q.Build.DownloadURL(ctx, token)
	}
	vault, err := enrollment.New(id)
	if err != nil {
		log.Fatal("invalid enrollment vault configuration")
	}
	w := worker{db, target, gh.Resolve, gh.TerraformFiles, a, healthy, vault.Allocate}
	if os.Getenv("DISPATCH_ENABLED") != "true" {
		log.Fatal("set DISPATCH_ENABLED=true to start dispatch")
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		e = w.step(ctx)
		cancel()
		if e != nil {
			if !errors.Is(e, sql.ErrNoRows) {
				log.Print("worker step failed: ", fmt.Sprintf("%T", e))
			}
			time.Sleep(2 * time.Second)
		}
	}
}
