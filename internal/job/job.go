// Package job defines the immutable execution shared by dispatcher and runner.
package job

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/pvarki/golang-hayfield/internal/source"
	"github.com/pvarki/golang-hayfield/internal/tfroot"
	"regexp"
	"strings"
	"time"
)

const (
	Order      = "a20cc10d-ef06-4cbf-a7f4-0fdbd84f989e"
	Solution   = "3847d867-f225-4c32-9e3e-38573a7bc5fd"
	Tenant     = "292a87c5-55cf-4187-96c2-80c925155ac4"
	Zone       = "solution.dev.pvarki.fi"
	LegacyZone = "preview." + Zone
	Account    = "arkitfstate"
	State      = "limsakone-state"
	Ledger     = "deployment-operations"
	Prefix     = "rg-k8s-preview"
)

var infraDigest = regexp.MustCompile("^[a-f0-9]{64}$")
var uuid = regexp.MustCompile("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
var pet = regexp.MustCompile("^[a-z]{1,15}-[a-z]{1,15}$")
var jobPath = regexp.MustCompile("^/subscriptions/" + Order + "/resourceGroups/[a-zA-Z0-9_-]+/providers/Microsoft[.]App/jobs/[a-z][a-z0-9-]{0,31}$")
var image = regexp.MustCompile("^arkidevcr-f5eggaemh3b7fva6[.]azurecr[.]io/[a-z0-9._/-]+@sha256:[0-9a-f]{64}$")

type Target struct{ JobID, Image, RunnerID string }

func ValidID(id string) bool { return uuid.MatchString(id) }

func (t Target) Valid() bool {
	return jobPath.MatchString(t.JobID) && image.MatchString(t.Image) && ValidID(t.RunnerID)
}

type Request struct {
	Target
	Build          source.Build
	ID             string
	Destroy        bool
	RequireChanges bool
	LEStaging      bool         `json:",omitempty"`
	Expires        string       `json:",omitempty"`
	EnrollmentKey  string       `json:",omitempty"`
	PetName        string       `json:",omitempty"`
	DNSZone        string       `json:",omitempty"`
	InfraPin       string       `json:",omitempty"`
	InfraDigest    string       `json:",omitempty"`
	Files          tfroot.Files `json:",omitempty"`
}

func (q Request) Valid() bool {
	if q.InfraPin != "" || q.InfraDigest != "" {
		if !source.ValidPin(q.InfraPin) || !infraDigest.MatchString(q.InfraDigest) {
			return false
		}
	}
	if q.Files != nil && !q.matchesFiles(q.Files) {
		return false
	}
	if q.DNSZone != "" && (q.DNSZone != Zone || q.PetName == "") {
		return false
	}
	if q.PetName != "" && !ValidPet(q.PetName) {
		return false
	}
	if q.Expires != "" {
		if _, err := time.Parse(time.DateOnly, q.Expires); err != nil {
			return false
		}
	}
	return q.Target.Valid() && q.Build.Valid() && ValidID(q.ID) && (!q.RequireChanges || q.Destroy)
}
func (q Request) matchesFiles(files tfroot.Files) bool {
	if q.InfraPin == "" {
		return files == nil
	}
	return files.Valid() && files.Digest() == q.InfraDigest
}

func ValidPet(name string) bool {
	return pet.MatchString(name) && !strings.HasSuffix(name, "-kid") && !strings.HasPrefix(name, "prv-")
}
func (q Request) Name() string {
	if q.PetName != "" {
		return q.PetName
	}
	return "prv-" + strings.ReplaceAll(q.ID, "-", "")[:12]
}
func (q Request) ZoneName() string {
	if q.DNSZone == "" {
		return LegacyZone
	}
	return q.DNSZone
}
func (q Request) Host() string { return q.Name() + "." + q.ZoneName() }
func (q Request) Key() string  { return Prefix + "/instance-" + q.ID + ".tfstate" }
func (q Request) Operation() string {
	if q.Destroy {
		return q.ID + "-destroy"
	}
	return q.ID + "-create"
}
func (q Request) Hash() string {
	b, _ := json.Marshal(q.Template())
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type Env struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Secret string `json:"secretRef,omitempty"`
}
type Resources struct {
	CPU    float64 `json:"cpu"`
	Memory string  `json:"memory"`
}
type Container struct {
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	Command   []string  `json:"command"`
	Args      []string  `json:"args"`
	Env       []Env     `json:"env"`
	Resources Resources `json:"resources"`
}
type Template struct {
	Containers []Container       `json:"containers"`
	Init       []json.RawMessage `json:"initContainers,omitempty"`
}

func (q Request) Template() Template {
	// Bind private Terraform source by digest. Only the runner claims the files.
	q.Files = nil
	raw, _ := json.Marshal(q)
	env := []Env{{Name: "PREVIEW_REQUEST", Value: string(raw)}}
	// #nosec G101 -- The literal names an ACA secret reference for the SSH public key.
	env = append(env, Env{Name: "TF_VAR_SSH_PUBLIC_KEY", Secret: "ssh-public-key"})
	return Template{Containers: []Container{{"deploy", q.Image, []string{"/runner"}, []string{"execute"}, env, Resources{1, "2Gi"}}}}
}
