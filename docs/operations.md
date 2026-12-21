# Hayfield operations

## Deploy a preview

Sign in with your Google Workspace account. Choose `main` or paste a link to
an open pull request in [opendefence-platform](https://github.com/pvarki/opendefence-platform).
Check the commit before you deploy.

For `main`, Hayfield uses the signed release for that commit. If the release
is still building, wait for it to finish. For a pull request, the preview VM
builds the selected commit from source. Only deploy changes you trust.
The build runs as root on the VM. Hayfield rejects pull requests from forks.

To test infrastructure changes, choose an open
[terraform-k8s-deployment PR](https://github.com/pvarki/terraform-k8s-deployment/pulls)
under **Infrastructure**. You can pair it with either platform source.
Drafts are welcome. No PR approval or per-PR runner build is required.
Only branches in that repository are eligible. Check the commit carefully
because the selected Terraform runs with the Azure job identity.

**Default** uses the infrastructure bundled with the runner. If the PR head
moves or the PR closes before dispatch, reload and select a current revision.
Once dispatched, the preview keeps the same files for creation and removal.

Each deployment creates a separate preview. Use a comment to tell previews
of the same commit apart. Everyone in the workspace can read comments.
Keep credentials out of them.

- **Days** defaults to 30. Hayfield sets the expiry date in UTC. An external
  service handles cleanup. An expired preview can still appear in the list.
- **Use Let's Encrypt staging** is on by default for each deployment.
  Clear it if your client needs a publicly trusted certificate.

The preview list shows when Terraform started and when the VM was ready.
If services take more than 25 minutes to start, refresh the list to see the
error. Hayfield continues to check service health.

Only the creator can select **Get admin code** on a ready preview.
Keep the code and enrollment link private. You can use either one once.

Any workspace member can remove a preview. Check its name and creator
before you confirm **Destroy**.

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

## Enable Terraform PRs

Apply migrations through `db/011.sql`. Upgrade the runner and all dispatchers
before rolling out the web UI. Older dispatchers ignore the infrastructure
choice. Grant the web and dispatcher GitHub App installations read access to
`pvarki/terraform-k8s-deployment` (pull requests and contents). Missing access
hides the PR choices and leaves the default infrastructure available.

Treat write access to that repository as permission to supply Terraform to
the preview job. The web app lists open heads and checks the submitted pin.
The dispatcher independently checks the base and head repository IDs, PR
number, state and commit, then saves the selected files in the operation.
Only the pin and digest go into the job template. The runner claims and
verifies the files through the existing reservation on create and destroy.

Hayfield keeps its resource group, expiry and platform bootstrap. The PR
supplies top-level Terraform files except `main.tf`, `outputs.tf` and
`userdata.tf`. The runner uses its bundled providers and modules, including
the pinned Talos module. New dependencies need a runner update. The Talos
branch defaults to Ubuntu/k3s. Selecting that branch alone does not supply
a Talos gallery image, admin CIDRs or a Talos workload installer.

To check a PR without Azure, set `PR` to its number and `SHA` to its full
head commit. Use a clean build directory for the optional local render.

```sh
HAYFIELD_TEST_GITHUB_TOKEN="$(gh auth token)" HAYFIELD_TEST_TERRAFORM_PIN="$PR@$SHA" \
  go test -count=1 -run TestLiveTerraformPR ./internal/source
git -C ../terraform-k8s-deployment fetch origin "refs/pull/$PR/head"
scripts/root.sh ../terraform-k8s-deployment "$PR@$SHA"
terraform -chdir=build/root init -backend=false -lockfile=readonly
terraform -chdir=build/root test
```

## Recover a preview

If a preview is blocked, compare the saved operation, the reservation and
the job execution before you retry. A job can start even if the dispatcher
never receives the response. Never delete a reservation to force a retry.

Hayfield uses the saved runner image and Terraform workspace to remove a
preview. Keep that image available until removal finishes. If Terraform
reports an empty destroy plan after a successful deployment, check the
state and the deployed resources before you mark the preview as removed.
