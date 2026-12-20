# Hayfield

Development preview portal for OpenDefence. Google Workspace members at
`opendefence.fi` can deploy the signed online package for the exact current
platform main commit or build an open platform PR from source. The optional **Days**
field defaults to 30. The portal calculates a UTC date at submission and
passes it as Terraform `EXPIRES`. The external cleanup service uses the
`fi.fdf.pilvi.expires` tag. The portal has no expiry scheduler. External
cleanup may leave a stale preview entry that needs reconciliation.
New main and PR previews use Let's Encrypt staging by default. Clear
**Use Let's Encrypt staging** for clients that require publicly trusted certificates.
The portal uses separate staging roots for health checks and admin enrollment.
Browsers and devices do not trust staging certificates by default.

For an upgrade, apply `db/008.sql` and `db/009.sql` in order. Update the runner and dispatcher
before the web app. Existing previews keep production certificates.
Apply `db/010.sql` after the old web and dispatcher replicas stop.
The old web app requires the original index.

The workspace list shows the Azure Terraform job start time in UTC.
A successful job end marks the VM provisioning time. If Azure omits the
end time, the dispatcher records when it detects success. Refresh the list
to see an error after 25 minutes of waiting for services. Health checks
continue. Older previews can lack timestamps.

Each submission creates a separate preview, even for the same commit on
`main` or a PR. Hayfield does not cap the number of previews. Use comments
to identify parallel tests.

Use **Destroy** when finished. [ORDER-Dev](https://hayfield.dev.pvarki.fi)
supports shared previews. Check the creator and preview name before confirming
removal. All signed-in members can remove any active preview. The portal
records the email of the first person who requested removal.

The Go binary embeds the dark theme and page template from `cmd/web`.
The portal uses native HTML controls. It needs no frontend build.
The optional `expiry.js` script shows the expiry date as you edit **Days**.
The server always calculates the date on submission.

The main lifecycle test on 2026-12-19 used v2026.12.6 and verified HTTPS
health for TAK, MTX, Matrix, Mumble and CryptPad. ACA executions
`job-limsakone-runner-dev-v9500of` and `job-limsakone-runner-dev-ty5fli1`
created and destroyed the same workspace. The test used the web database
role with separate synthetic actors. It verified that the state, preview
resource group and DNS A record list were empty after removal.

## Try the resolver without deploying

With Go 1.27.4 and permission to read the private platform repository, run

```sh
GH_TOKEN="$(gh auth token)" go run ./cmd/resolve
```

The command only reads GitHub. It checks the main ref, the matching successful
release workflow run, CalVer tag and online archive uploaded by Actions.
It prints the **release archive** SHA-256, which differs from the OCI digest.
No older release is selected while a new build is pending.

## Pull requests

Paste an open, same-repository platform PR URL into the portal, check the
resolved commit and deploy. For a read-only check, run

```sh
GH_TOKEN="$(gh auth token)" go run ./cmd/resolve https://github.com/pvarki/opendefence-platform/pull/174
```

PR links use TIP. The web app and dispatcher check the open PR head and
SHA-256 of its GitHub source archive. The VM verifies the archive, builds
the cloud package with ZARF_CONNECTED=true and deploys it online. No PR
release or publisher workflow is required. Forks are rejected. Only deploy
trusted changes because the PR task runs as root on the preview VM.
Existing packaged previews retain their saved runner and destroy metadata.

## Architecture

Three separate user-assigned managed identities in FDF-PVARKI-ORDER-Dev.
Attach one to each workload and grant each pull access to its own ACR image.

| Workload                                    | Identity                     | Permissions                                                                                                                                                         |
| ------------------------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| web, HTTPS port 8080                        | id-pvarki-preview-web        | preview_web DB role, its own Key Vault secrets and RMAPI signing                                                                                                    |
| dispatcher, no ingress, minimum one replica | id-pvarki-preview-dispatcher | preview_dispatcher DB role, RMAPI key rotation, its GitHub credentials, Container Apps Jobs Operator on the one job and Storage Blob Data Contributor on the ledger |
| runner, manual ACA job                      | id-pvarki-deployment-dev     | Reader on the job, Storage Blob Data Contributor on state and ledger, deployment rights in FDF-PVARKI-SOLUTION-Dev, its own secret references                       |

Treat job start permission as privileged. It can override a whole execution
template. Keep the web app away from ARM job actions, Blob state and runner
secrets. Scope permissions at the smallest practical level. In SOLUTION-Dev precreate the
North Europe resource group `rg-k8s-preview-limsakone`. Grant the runner
Contributor on that group and DNS zone read plus A record read/write/delete
on `solution.dev.pvarki.fi` in `FDF-PVARKI-SOLUTION-static`. These permissions
cover all A records there. Preserve the legacy delegated zone and its
runner grant for older deployments.

## Setup

1. Bind `hayfield.dev.pvarki.fi` to the web app with HTTPS in the ORDER-Dev
   `dev.pvarki.fi` zone. Set the Google OAuth audience to Internal and create
   a Web application with redirect URI
   `https://hayfield.dev.pvarki.fi/oidc/callback`. Use scopes `openid email`.
   Set `GOOGLE_CLIENT_ID` and reference the Key Vault secret
   `limsakone-google-client-secret` via ACA as `GOOGLE_CLIENT_SECRET`.
   In ORDER-Dev, open `FDF-PVARKI-ORDER-Dev-common` → `kv-limsakone-dev`
   → Secrets → Generate/Import. Store the Google secret under that name.
   Grant the web identity Key Vault Secrets User on this secret only.
   Use the versionless reference
   `https://kv-limsakone-dev.vault.azure.net/secrets/limsakone-google-client-secret`.
   The default `PUBLIC_ORIGIN` is `https://hayfield.dev.pvarki.fi`.
   Keep the HTTPS binding for `order.dev.pvarki.fi`. It redirects browser
   visits to Hayfield. Sign in again on the new host.
   Use separate OAuth clients for other origins. The server verifies the
   signed Workspace domain, nonce, issuer and audience and uses the Google
   subject to identify the owner. All signed-in Workspace users can see each
   active preview and request its removal when actions are enabled. The
   portal records the creator and first requester by verified email. Keep secrets out of Git, logs and Terraform inputs.
2. Run `psql "$SETUP_URL" -v ON_ERROR_STOP=1 -f db/001.sql -f db/002.sql -f db/003.sql -f db/004.sql -f db/005.sql -f db/006.sql -f db/007.sql -f db/008.sql -f db/009.sql -f db/010.sql` once as the
   schema owner on an empty database. Give separate login users membership
   in the two NOLOGIN roles. Set each app's own TLS-verified `DATABASE_URL`
   through a secret reference. Neither login should own tables or inherit
   the other role.
3. For each workload configure `GITHUB_APP_ID`, `GITHUB_INSTALLATION_ID`
   and PEM `GITHUB_APP_KEY`. ORDER-Dev shares the installation and uses a
   different private key for each workload. Both keys have the same GitHub
   permissions. Install on pvarki/opendefence-platform only.
   Grant read access to Contents, Pull requests and Actions.
4. Create the private `deployment-operations` ledger container alongside
   the private `limsakone-state` container in `arkitfstate`. Disable lifecycle deletion on the ledger.
   The new UUID-based workspaces are reserved for this service. Do not
   point other pipelines at them. No legacy instance adoption.
5. Configure a manual job with one replica, one completion, zero retries,
   7200 seconds timeout, 1 CPU and 2 GiB. Supply only `ssh-public-key`
   via Key Vault. The dispatcher obtains the temporary download URL using
   its GitHub App and stores it in the ledger until the runner claims it.
   The runner has no GitHub credentials. No default job arguments. The runner requires
   a matching request and conditional execution claim. A signed temporary
   GitHub download URL reaches VM user data and Terraform state. Only the
   pinned archive can be downloaded with it. Treat state as confidential.
6. Set dispatcher `AZURE_CLIENT_ID` and `RUNNER_CLIENT_ID` to the respective
   managed identity client IDs, `JOB_ID` to the ORDER-Dev resource ID and
   `RUNNER_IMAGE` to the approved digest in
   `arkidevcr-f5eggaemh3b7fva6.azurecr.io`. Set `DISPATCH_ENABLED=true`
   only after checking permissions and capacity. Set web `AZURE_CLIENT_ID` to its own managed
   identity client ID.

## Server comments

Apply migration 007 before updating web. Main and PR deployments accept an
optional comment of up to 300 characters. Everyone in the workspace can
read it. Keep credentials out of comments. Existing servers start blank.

## Deployment names

New previews reserve a random adjective and animal when submitted, for
example `happy-goat.solution.dev.pvarki.fi`. The unique constraint
keeps names reserved after removal. The portal retries name collisions up
to 32 times. UUIDs still identify the database row, ledger and state file.

Apply migrations 005 and 006 before rolling out the dispatcher and its pinned runner.
Roll out the web app last after the old dispatcher has stopped. New submissions
save the zone in the database and operation request. An omitted zone always
means `preview.solution.dev.pvarki.fi`, including for existing pet names.
Older requests omit the name and retain their original `prv-…` hostname.
Keep the name-aware dispatcher and runner available for recovery and removal.

## First admin enrollment

On a ready preview, the creator can select **Get admin code**. Use the code
or the enrollment link once. Keep both private. Shared viewing and removal
do not grant enrollment rights. RMAPI controls redemption and enrollment.
The five-minute lifetime applies to the signed JWT, not the code.

1. Apply `db/004.sql` once if migrations 001–003 already ran. Provision
   `kv-limsakone-dev/keys/limsakone-rmapi` in the static infrastructure
   root as non-exportable RSA-3072 with sign and verify operations.
   Assign the web identity only sign and the dispatcher only rotate on
   that key. The runner needs neither permission.
2. Roll out the new runner digest and dispatcher together, then the web app.
   Keep previous runner images for removal. A preview admitted before this
   update has no version binding and must be recreated to use this feature.
3. For each new preview the dispatcher rotates the key once at admission,
   saves the version in the preview row and puts only the base64 SPKI public
   PEM in the immutable operation. A failed transaction can leave an unused
   version. Keep versions used by live previews enabled. Never use latest
   for signing. The runner passes `EXTERNAL_JWT_PUBKEY_B64` to Zarf.
   RMAPI loads it as `external.pub`. Separate versions prevent an untrusted
   preview replaying an enrollment JWT against a different one.
4. The web app signs a five-minute RS256 token with the portal hostname as
   issuer, a fresh UUID nonce and `anon_admin_session: true`. It exchanges
   the token at `/api/v1/token/jwt/exchange` and uses the returned bearer at
   `/api/v1/token/code/generate`. Only the code and login link reach the
   browser. Keep tokens, code responses and login URLs out of logs.

## Build and test

Run `prek run --all-files` with Go and gosec installed. CI checks the Go
hooks and tests on pull requests and pushes to main. Pull requests also
check that the version in `.bumpversion.toml` differs from the base branch.

After checks pass on same-repository PRs and pushes to main, the shared
`publish-image` action builds Linux amd64 images on `arc-runner-set` for
GHCR and the shared ACR. Under `pvarki/`, web is `hayfield-server`,
dispatcher is `hayfield-worker` and runner is `hayfield-tool`.
The action reads `MAJOR.MINOR.PATCH+YYMMDD` from `.bumpversion.toml`.
Use `uvx bump-my-version bump patch` for a patch release. The build part
uses the calendar date. Publishing leaves ACA image pins unchanged.

Dev still uses the original Azure resource names, vault keys, state and tags.
Promote the Hayfield images by digest to `limsakone/web`, `limsakone/dispatcher`
and `limsakone/runner`, respectively. Keep the old runner images available.
Existing previews use their saved runner for removal.

Only the runner build checks out `pvarki/terraform-k8s-deployment` using
the read-only deploy key in `TERRAFORM_K8S_DEPLOYMENT_SSH_KEY`. Local and
CI builds use the commit in `scripts/terraform-k8s-deployment.rev`.

```sh
go vet ./...
go test -race ./...
# Optional. Use a disposable database initialized with all migrations.
TEST_DATABASE_URL="$SETUP_URL" go test -count=1 ./cmd/dispatcher
# Optional authenticated read. Downloads and hashes the live release archive.
HAYFIELD_TEST_GITHUB_TOKEN="$(gh auth token)" go test -count=1 ./internal/source
# The sibling checkout must contain the reviewed k8s infrastructure commit.
scripts/root.sh ../terraform-k8s-deployment
for target in web dispatcher runner; do
  docker buildx build --platform linux/amd64 --load --target "$target" -t "preview-$target:local" .
done
```

The root script requires a clean build/root directory. It selects only the
pinned infrastructure files and keeps the expiry tag on preview resources,
including the managed data disk. The shared group and zone have no per-preview
expiry. The runner build tests the default and override with mock providers. Main bootstrap uses
the release archive, verifies its digest and Zarf signer, then deploys in
connected mode. No PR-controlled Terraform, shell parameters or runner image.
The VM needs outbound access. The pinned deployment module defines NSG
ingress, including TAK, Matrix RTC, MediaMTX, Mumble and key-only SSH.
SSH defaults to all IPv4 sources. The Kubernetes API has no public rule
unless admin networks are supplied. Hayfield adds no guest firewall.

## Recovery

Each instance owns a unique state key. The worker locks a row for each
step. A conditional create on a permanent Blob grants exactly one start
attempt per operation. The runner verifies its execution template and claims
that blob before running Terraform. A lost start response can recover from
the claim. If no claim arrives, inspect ARM execution history and logs
against the immutable operations row. Never delete a reservation to retry.
A rejected or ambiguous start without an execution name requires operator
reconciliation. Stop during create waits for a verified terminal result.
A missing operation or a mismatch between the saved request and Azure
puts that deployment in `Blocked`. Check the operation, reservation and
execution before resuming it. Transient errors retry automatically.
Destroy uses the saved runner, job and workspace without resolving GitHub.
Keep old digests available. Reconcile failed removal against state and Azure
resources. A previously successful deployment requires a nonempty destroy
plan. No automatic replay, rollback, migration or forced unlock.

## Sign-in testing

Set `LOGIN_ONLY=true` on the web app to test the normal Google flow with
PostgreSQL sessions before configuring GitHub. Reference the client ID from
`limsakone-google-client-id` and the secret from `limsakone-google-client-secret`.
This mode omits the resolve, deploy and destroy routes. Keep dispatch disabled
until the runner is ready. Remove the flag once GitHub is configured.
The default then allows signed-in users to check main and PRs. Each replica
logs the main resolution result on startup in this mode. Set
`DEPLOY_ENABLED=true` on the web app only when ready to accept deploy and
destroy requests. The dispatcher has a separate `DISPATCH_ENABLED` flag.

## Rollout and review

The [preview plan](docs/hayfield_pr_preview_plan.md) and [ACA handoff](docs/aca_jobs_handoff.md)
record the original design and island constraints. Use the settings above for the live service.

1. Review the [pinned infrastructure source](https://github.com/pvarki/terraform-k8s-deployment/pull/48).
   Keep the pinned commit available when merging.
2. [TIP deployments](https://github.com/pvarki/golang-hayfield/pull/5) build open
   platform PRs on the VM. They do not require the proposed
   [platform publisher](https://github.com/pvarki/opendefence-platform/pull/176).
   Main still uses a signed release.
3. See the [Dev inventory](https://github.com/pvarki/terraform-static-infra/pull/62)
   for the imported resources and verify the Terraform plan before rollout.

The [legacy migration](https://github.com/c5bravo/typescript-limsakone-server/pull/93)
has a separate merge order for Miniwerk, the server and the platform job.
