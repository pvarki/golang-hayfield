# Limsakone

Development preview portal for OpenDefence. Google Workspace members at
`opendefence.fi` can deploy the signed online package for the exact current
platform main commit or a verified platform PR. The optional **Days**
field defaults to 30. The portal calculates a UTC date at submission and
passes it as Terraform `EXPIRES`. The external cleanup service uses the
`fi.fdf.pilvi.expires` tag. The portal has no expiry scheduler. External
cleanup may leave a stale preview entry that needs reconciliation.
Use **Destroy** when finished. [ORDER-Dev](https://order.dev.pvarki.fi)
supports shared previews. Check the creator and preview name before confirming
removal. All signed-in members can remove any active preview. The portal
records the email of the first person who requested removal.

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

PR publishing requires review and installation of [preview.yml](integrations/preview.yml)
as `.github/workflows/preview.yml` on the protected main branch of
`pvarki/opendefence-platform`. It is inactive here. After the PR checks pass,
separate jobs build the untrusted head, sign the archive and publish a
prerelease. The resolver checks the exact head, publisher run, asset ID and
digest. Missing packages stay pending. Forks and component repositories
are unsupported. Signed PR code still needs an isolated environment.

## Architecture

Three separate user-assigned managed identities in FDF-PVARKI-ORDER-Dev.
Attach one to each workload and grant each pull access to its own ACR image.

| Workload | Identity | Permissions |
|---|---|---|
| web, HTTPS port 8080 | id-pvarki-preview-web | preview_web DB role and its own Key Vault secrets |
| dispatcher, no ingress, minimum one replica | id-pvarki-preview-dispatcher | preview_dispatcher DB role, its GitHub credentials, Container Apps Jobs Operator on the one job and Storage Blob Data Contributor on the ledger |
| runner, manual ACA job | id-pvarki-deployment-dev | Reader on the job, Storage Blob Data Contributor on state and ledger, deployment rights in FDF-PVARKI-SOLUTION-Dev, its own secret references |

Treat job start permission as privileged. It can override a whole execution
template. Keep the web app away from ARM job actions, Blob state and runner
secrets. Scope permissions at the smallest practical level. In SOLUTION-Dev precreate the
North Europe resource group `rg-k8s-preview-limsakone` and delegate
`preview.solution.dev.pvarki.fi` to a separate zone in
`FDF-PVARKI-SOLUTION-static`. Grant the runner Contributor on the preview
group and DNS Zone Contributor on the child zone. The group and zone
survive preview destruction. Leave subscription-wide permissions unset.

## Setup

1. Bind `order.dev.pvarki.fi` to the web app with HTTPS in the ORDER-Dev
   `dev.pvarki.fi` zone. Set the Google OAuth audience to Internal and create
   a Web application with redirect URI
   `https://order.dev.pvarki.fi/oidc/callback`. Use scopes `openid email`.
   Set `GOOGLE_CLIENT_ID` and reference the Key Vault secret
   `limsakone-google-client-secret` via ACA as `GOOGLE_CLIENT_SECRET`.
   In ORDER-Dev, open `FDF-PVARKI-ORDER-Dev-common` → `kv-limsakone-dev`
   → Secrets → Generate/Import. Store the Google secret under that name.
   Grant the web identity Key Vault Secrets User on this secret only.
   Use the versionless reference
   `https://kv-limsakone-dev.vault.azure.net/secrets/limsakone-google-client-secret`.
   The default `PUBLIC_ORIGIN` is `https://order.dev.pvarki.fi`.
   Use separate OAuth clients for other origins. The server verifies the
   signed Workspace domain, nonce, issuer and audience and uses the Google
   subject for per-user limits. All signed-in Workspace users can see each
   active preview and request its removal when actions are enabled. The
   portal records the creator and first requester by verified email. Keep secrets out of Git, logs and Terraform inputs.
2. Run `psql "$SETUP_URL" -v ON_ERROR_STOP=1 -f db/001.sql -f db/002.sql -f db/003.sql` once as the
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
   only after checking permissions and capacity. The web app needs none of
   these settings. One owner is limited to two active previews, ten globally.

## Build and test

```sh
go vet ./...
go test -race ./...
# Optional. Use a disposable database initialized with all migrations.
TEST_DATABASE_URL="$SETUP_URL" go test -count=1 ./cmd/dispatcher
# Optional authenticated read. Downloads and hashes the live release archive.
LIMSA_TEST_GITHUB_TOKEN="$(gh auth token)" go test -count=1 ./internal/source
# The sibling checkout must contain the reviewed k8s infrastructure commit.
scripts/root.sh ../terraform-k8s-deployment
for target in web dispatcher runner; do
  docker buildx build --platform linux/amd64 --load --target "$target" -t "preview-$target:local" .
done
```

The root script requires a clean build/root directory. It selects only the
pinned infrastructure files and keeps the expiry tag on preview resources,
including the managed data disk. The shared group and zone have no per-preview
expiry. The runner build tests the default and override with mock providers. Preview bootstrap uses
the release archive, verifies its digest and Zarf signer, then deploys in
connected mode. No PR-controlled Terraform, shell parameters or runner image.
The VM needs outbound access. Only HTTP and HTTPS are open to the public.
Use Azure Run Command for operator diagnostics. SSH ingress is omitted.

## Recovery

Each instance owns a unique state key. The worker locks a row for each
step. A conditional create on a permanent Blob grants exactly one start
attempt per operation. The runner verifies its execution template and claims
that blob before running Terraform. A lost start response can recover from
the claim. If no claim arrives, inspect ARM execution history and logs
against the immutable operations row. Never delete a reservation to retry.
A rejected or ambiguous start without an execution name requires operator
reconciliation. Stop during create waits for a verified terminal result.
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

The [preview plan](docs/limsakone_pr_preview_plan.md) and [ACA handoff](docs/aca_jobs_handoff.md)
record the original design and island constraints. Use the settings above for the live service.

1. Review the [pinned infrastructure source](https://github.com/pvarki/terraform-k8s-deployment/pull/48).
   Keep the pinned commit available when merging.
2. Review the [platform publisher](https://github.com/pvarki/opendefence-platform/pull/176)
   before merging it to platform main. Exercise a fresh, same-repository PR
   through publication, resolution, deployment and destruction.
3. Follow the [static infrastructure handoff](https://github.com/pvarki/terraform-static-infra/pull/62)
   after the lifecycle and recovery checks. Merging the inventory does not import resources.

The [legacy migration](https://github.com/c5bravo/typescript-limsakone-server/pull/93)
has a separate merge order for Miniwerk, the server and the platform job.
