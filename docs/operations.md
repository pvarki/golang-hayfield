# Hayfield operations

## Deploy a preview

Sign in with your Google Workspace account. Choose `main` or paste a link to
an open pull request in [opendefence-platform](https://github.com/pvarki/opendefence-platform).
Check the commit before you deploy.

For `main`, Hayfield uses the signed release for that commit. If the release
is still building, wait for it to finish. For a pull request, the preview VM
builds the selected commit from source. Only deploy changes you trust.
The build runs as root on the VM. Hayfield rejects pull requests from forks.

Each deployment creates a separate preview. Use a comment to tell previews
of the same commit apart. Everyone in the workspace can read comments.
Keep credentials out of them.

- **Days** defaults to 30. Hayfield sets the expiry date in UTC. An external
  service handles cleanup. An expired preview can still appear in the list.
- **Use Let's Encrypt staging** is on by default for each deployment.
  Clear it if your client needs a publicly trusted certificate.

The preview list shows when Terraform started and when the VM was ready.
As services become healthy, the list shows how long each took from VM
readiness to its first successful RMAPI check, rounded to the nearest second.
If services take more than 25 minutes to start, refresh the list to see the
error. Hayfield continues to check service health.

Only the creator can select **Get admin code** on a ready preview.
Keep the code and enrollment link private. You can use either one once.

Any workspace member can remove a preview. Check its name and creator
before you confirm **Destroy**.

## Compare service startup times

While a preview is starting, the dispatcher records the first UTC timestamp
at which `/api/v1/healthcheck/services` reports that service as healthy.
This means the service replied to the RMAPI health webhook and reported
itself healthy. Kubernetes readiness is a separate signal.
The dispatcher waits 20 seconds between checks, so the observed time can
lag actual readiness. Older previews have no history.

Select **Kubernetes readiness** on a preview to see when each Kubernetes
Service first had a ready, non-terminating endpoint. Times are relative
to VM provisioning. The button appears once the VM reports data. These
observations never change whether Hayfield marks the preview ready.

New VMs sample EndpointSlices every 10 seconds for one hour after the node
becomes ready. The VM sends only namespace/service names and timestamps
to `PUT /readiness/{preview-id}` using a preview-specific bearer token.
If the portal uses a custom `PUBLIC_ORIGIN`, set it on the runner job too.
The first observations are stored in `k8s_first_ready_at`. Substitute this
column in the query below to compare Kubernetes timings.

```sql
SELECT pet_name, revision, vm_up_at, service.key AS service_name,
       service.value::timestamptz - vm_up_at AS startup_time
FROM previews
CROSS JOIN LATERAL jsonb_each_text(service_first_healthy_at) AS service
ORDER BY service.key, vm_up_at DESC;
```

## Check a build without deploying

Run these commands from the repository root with read access to the platform
repository. Set `PR_URL` to an open pull request URL for the second command.

```sh
GH_TOKEN="$(gh auth token)" go run ./cmd/resolve
GH_TOKEN="$(gh auth token)" go run ./cmd/resolve "${PR_URL:?Set PR_URL}"
```

The resolver reads GitHub and prints the commit and archive digest.

## Build and test

Run the checks from the repository root.

```sh
prek run --all-files
go vet ./...
go test -race ./...
```

For dispatcher integration tests, use a disposable PostgreSQL database.
Apply the migrations in `db/` in numeric order. Export `TEST_DATABASE_URL` as
the database connection string.

```sh
go test -count=1 ./cmd/dispatcher
```

To build the images, use a sibling checkout of `terraform-k8s-deployment`
that contains the commit in `scripts/terraform-k8s-deployment.rev`.
Start with an empty `build/` directory.

```sh
scripts/root.sh ../terraform-k8s-deployment
for target in web dispatcher runner; do
  docker buildx build --platform linux/amd64 --load --target "$target" -t "preview-$target:local" .
done
```

## Recover a preview

If a preview is blocked, compare the saved operation, the reservation and
the job execution before you retry. A job can start even if the dispatcher
never receives the response. Never delete a reservation to force a retry.

Hayfield uses the saved runner image and Terraform workspace to remove a
preview. Keep that image available until removal finishes. If Terraform
reports an empty destroy plan after a successful deployment, check the
state and the deployed resources before you mark the preview as removed.
