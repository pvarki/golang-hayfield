package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pvarki/golang-hayfield/internal/job"
)

// Terraform's Azure backend speaks IMDS. Keep ACA's identity header in the
// runner and expose only the required audiences on replica loopback.
func identity(a *job.Azure) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		audience := strings.TrimSuffix(r.URL.Query().Get("resource"), "/")
		if r.Method != "GET" || r.URL.Path != "/token" || (audience != "https://management.azure.com" && audience != "https://storage.azure.com" && audience != "https://graph.microsoft.com") {
			http.Error(w, "denied", 403)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		t, e := a.Token(ctx, audience)
		if e != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"access_token": t.Token, "expires_on": fmt.Sprint(t.ExpiresOn.Unix()), "token_type": "Bearer", "resource": audience})
	}
}

type command func(int, ...string) error

func terraform(q job.Request, plan string, run command) error {
	if !q.Valid() {
		return job.Conflict
	}
	if e := run(0, "init", "-input=false", "-lockfile=readonly", "-plugin-dir=/providers", "-backend-config=storage_account_name="+job.Account, "-backend-config=container_name="+job.State, "-backend-config=key="+q.Key()); e != nil {
		return e
	}
	args := []string{"plan", "-input=false", "-out=" + plan}
	expected := 0
	if q.Destroy {
		args = append(args, "-destroy")
		if q.RequireChanges {
			args = append(args, "-detailed-exitcode")
			expected = 2
		}
	}
	if e := run(expected, args...); e != nil {
		return e
	}
	return run(0, "apply", "-input=false", plan)
}
func execute(ctx context.Context) error {
	var q job.Request
	if json.Unmarshal([]byte(os.Getenv("PREVIEW_REQUEST")), &q) != nil || !q.Valid() {
		return job.Conflict
	}
	a, e := job.New(q.RunnerID)
	if e != nil {
		return e
	}
	url, e := a.Claim(ctx, q, os.Getenv("CONTAINER_APP_JOB_EXECUTION_NAME"))
	if e != nil {
		return e
	}
	key := strings.TrimSpace(os.Getenv("TF_VAR_SSH_PUBLIC_KEY"))
	if key == "" {
		return errors.New("missing public key")
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return e
	}
	server := http.Server{Handler: identity(a), ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(listener)
	defer server.Close()
	dir, e := os.MkdirTemp("", "plan-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	env := []string{"HOME=" + dir, "PATH=/usr/local/bin:/usr/bin:/bin", "TF_IN_AUTOMATION=true", "ARM_USE_MSI=true", "ARM_USE_AZUREAD=true", "ARM_USE_CLI=false", "ARM_TENANT_ID=" + job.Tenant, "ARM_SUBSCRIPTION_ID=" + job.Solution, "ARM_MSI_ENDPOINT=http://" + listener.Addr().String() + "/token",
		"TF_VAR_SUBSCRIPTION_ID=" + job.Solution, "TF_VAR_USE_MANAGED_IDENTITY=true", "TF_VAR_DEPLOYMENT_NAME=" + q.Name(), "TF_VAR_RESOURCE_GROUP_NAME_PREFIX=" + job.Prefix, "TF_VAR_ZONE_DNS_NAME=" + q.ZoneName(), "TF_VAR_ZONE_RESOURCE_GROUP=FDF-PVARKI-SOLUTION-static", "TF_VAR_SSH_PUBLIC_KEY=" + key,
		"TF_VAR_GHCR_USER=", "TF_VAR_GHCR_TOKEN=", "TF_VAR_PACKAGE_URL=" + url, "TF_VAR_PACKAGE_SHA=" + strings.TrimPrefix(q.Build.Digest, "sha256:"), "TF_VAR_SIGNER=" + q.Build.Signer(), "TF_VAR_UI_THEME=fdf"}
	if q.Build.TIP {
		env = append(env, "TF_VAR_DEPLOYMENT_TYPE=TIP", "TF_VAR_DEPLOYMENT_POINTER="+q.Build.SHA)
	}
	if !q.Destroy {
		if origin := os.Getenv("PUBLIC_ORIGIN"); origin != "" {
			env = append(env, "TF_VAR_READINESS_ORIGIN="+origin)
		}
		if q.EnrollmentKey == "" {
			return errors.New("missing enrollment public key")
		}
		env = append(env, "TF_VAR_EXTERNAL_JWT_PUBKEY_B64="+q.EnrollmentKey,
			"TF_VAR_READINESS_ID="+q.ID, "TF_VAR_READINESS_TOKEN="+q.ReadinessToken)
	}
	if q.LEStaging {
		env = append(env, "TF_VAR_LETSENCRYPT_ENVIRONMENT=staging")
	}
	if q.Expires != "" {
		env = append(env, "TF_VAR_EXPIRES="+q.Expires)
	}
	return terraform(q, filepath.Join(dir, "preview.tfplan"), func(expected int, args ...string) error {
		log.Printf("terraform %s", args[0])
		cmd := exec.CommandContext(ctx, "/usr/local/bin/terraform", append(args, "-no-color")...)
		var diagnostics bytes.Buffer
		cmd.Stderr = &diagnostics
		cmd.Env = env
		// Plan output, diagnostics and the short-lived URL must stay out of logs.
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != expected {
			if err == nil {
				return errors.New("empty destroy plan requires reconciliation")
			}
			codes := regexp.MustCompile(`Microsoft[.][A-Za-z]+(/[A-Za-z]+)+/(read|write|action|delete)|AuthorizationFailed|InvalidResourceReference|ResourceNotFound|ResourceGroupNotFound|AuthenticationFailed|AuthorizationPermissionMismatch|PermissionDenied|InvalidParameter|SkuNotAvailable|OperationNotAllowed|[A-Za-z]+QuotaExceeded|Forbidden|status (?:code )?[0-9]{3}|[0-9]{3} [(][A-Za-z ]+[)]|ManagedIdentityAuthorizer|[Ii]nvalid value for input variable`).FindAllString(diagnostics.String(), 10)
			return fmt.Errorf("terraform %s failed: %w (%v)", args[0], err, codes)
		}
		return nil
	})
}
func main() {
	if len(os.Args) != 2 || os.Args[1] != "execute" {
		log.Fatal("expected execute")
	}
	if e := execute(context.Background()); e != nil {
		log.Fatal(e)
	}
}
