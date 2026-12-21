package main

import (
	"errors"
	"github.com/pvarki/golang-hayfield/internal/job"
	"github.com/pvarki/golang-hayfield/internal/source"
	"slices"
	"strings"
	"testing"
)

func TestDestroy(t *testing.T) {
	q := job.Request{ID: job.Order, Target: job.Target{JobID: "/subscriptions/" + job.Order + "/resourceGroups/test/providers/Microsoft.App/jobs/deploy", Image: "arkidevcr-f5eggaemh3b7fva6.azurecr.io/test@sha256:" + strings.Repeat("a", 64), RunnerID: job.Solution}, Build: source.Build{Source: "main", SHA: strings.Repeat("a", 40), Version: "2026.12.6", Digest: "sha256:" + strings.Repeat("c", 64), AssetID: 1, RunID: 3}, Destroy: true, RequireChanges: true}
	var steps []string
	e := terraform(q, "planfile", func(code int, args ...string) error {
		steps = append(steps, args[0])
		if args[0] == "init" && (!slices.Contains(args, "-get=false") || !slices.Contains(args, "-lockfile=readonly") || !strings.HasSuffix(args[len(args)-1], "rg-k8s-preview/instance-"+job.Order+".tfstate")) {
			t.Fatal(args)
		}
		if args[0] == "plan" && code == 2 && strings.Join(args[3:], " ") == "-destroy -detailed-exitcode" {
			return errors.New("empty state")
		}
		return nil
	})
	if e == nil || strings.Join(steps, " ") != "init plan" {
		t.Fatal(steps, e)
	}
}
