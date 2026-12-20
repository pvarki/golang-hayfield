# Limsakone for OpenDefence platform previews

> Historical planning document. For the deployed Go service, follow the [current setup](../README.md) and [Dev inventory](https://github.com/pvarki/terraform-static-infra/pull/62). The access checks and proposed permissions below predate the dedicated vault, preview group and state container.

19 December 2026 · Implementation plan · [ACA environments and access](aca_jobs_handoff.md)

**Sign in with an opendefence.fi Workspace account and choose Deploy main
or paste a GitHub PR link.** Both paths deploy OpenDefence on k8s. The
service selects the package, shows progress and returns a working URL.
Any signed-in Workspace member can confirm Destroy for any preview.

Start with PVARKI development. Run both Container Apps and the manual ACA job in
FDF-PVARKI-ORDER-Dev and create disposable instances in FDF-PVARKI-SOLUTION-Dev.
Google sign-in and GitHub access require connectivity. Keep this first
release independent of the island network.

## One screen

    OpenDefence platform · main · 7ae41bd · v2026.12.5    [ Deploy main ]

    [ Paste a GitHub pull request URL                 ]    [ Deploy PR ]

    My previews
    opendefence-platform · main · 7ae41bd · Ready     [ Open ] [ Copy URL ] [ Destroy ]
    opendefence-platform #123   · e093fa1 · Starting                       [ Destroy ]

The example revisions and PR are illustrative. Resolve main on page load.
Deploy main works with an empty PR field and never reads it. Resolve the PR
on paste and show its title, source link, exact revision and build status.
If the selected revision changes before submission, refresh the displayed
build and require a new click. A later push never changes a running instance.

No cart, product choice, manager approval, scheduling, expiration
worker, reminder emails or automatic teardown on PR close. Creation starts
immediately. A closed PR remains destroyable. Use a simple active-instance cap
per user and a global cap to bound concurrent spend. Show owners and active
resources to the operations team so abandoned instances can be removed manually.
The cap does not bound lifetime costs. Keep authentication expiry, worker
leases and provider timeouts for correctness.

## Three Go programs, three managed identities

Use one Go module with three commands, built into separate non-root images.
Share the typed operation contract and validation code. Only the runner
image contains Terraform, locked providers and the reviewed k8s root.
The preview service needs no Node.js runtime, frontend build or Compose support.
The existing store and its legacy cleanup path remain independent.

```text
Browser → web (ACA app, HTTPS) → PostgreSQL request queue
                                      ↓
                             dispatcher (ACA app, no ingress)
                                      ↓ ACA Jobs Start
                             runner (manual ACA job) → SOLUTION-Dev
```

| Go command       | Proposed user-assigned managed identity | Responsibilities and permissions                                                                                                                                                                                                                                                                    |
| ---------------- | --------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cmd/web`        | `id-pvarki-preview-web`                 | Serve HTML with `net/http` and `html/template`, handle Google OIDC and sessions, resolve source metadata, submit requests and show status. Read only its own login, session and GitHub credentials.                                                                                                 |
| `cmd/dispatcher` | `id-pvarki-preview-dispatcher`          | Poll PostgreSQL with `pgx`, verify the requested source and publisher independently, reserve workspaces, start jobs and reconcile results. Read its own verification credentials. Grant Container Apps Jobs Operator on the one job and Storage Blob Data Contributor on the ledger container only. |
| `cmd/runner`     | `id-pvarki-deployment-dev`              | Verify its execution, claim the operation and run the Terraform CLI. Grant Reader on its job, Storage Blob Data Contributor on the ledger and state containers, access to required deployment secrets and the target resource permissions in the [ACA handoff](aca_jobs_handoff.md).                |

Attach only the named identity to each workload. Select it explicitly with
the Azure SDK for Go. Grant each identity pull access to its own image.
Keep the dispatcher running with at least one replica. The runner is invoked
only by a manual job start and has no PostgreSQL or web session access.
Use separate database roles for the web app and dispatcher. Give the web
role access to sessions, limited request submission and status views. Only
the dispatcher can write trusted deployment records, results and leases.

### Request and execution boundary

1. The web app authenticates the requester and records a create or destroy intent.
   A create carries a source and expected SHA. A destroy references an existing
   preview ID. Derive the actor from the session. Reject extra request fields.
2. The dispatcher claims the intent under a database lease. Recheck the preview ID,
   limits and stop intent. For creates, resolve GitHub and verify the artifact
   again. Build the complete execution template from trusted configuration.
   For destroys, use the saved deployment record without consulting GitHub.
3. Persist the immutable operation before starting the job. The dispatcher
   authenticates as itself and specifies the **runner** identity in the saved
   request. Never pass an Azure access token from one component to another.
4. The Go runner checks its actual ACA execution against the reserved request,
   runner digest and workspace owner. Claim the ledger with a conditional
   write before Terraform init. Invoke the pinned CLI with explicit arguments,
   apply the saved plan and redact secrets and state from logs.
5. The dispatcher verifies the execution and claim, records the outcome,
   checks readiness and exposes safe status through PostgreSQL.

Use [server PR #93](https://github.com/c5bravo/typescript-limsakone-server/pull/93)
as a protocol reference. Implement the job template, canonical request digest,
Blob conditional writes, claim and recovery in Go. Test both Go programs with
shared request and ledger fixtures. Give previews their own queue without
approval or calendar fields.

**Job start is privileged.** [ACA supports execution template overrides](https://learn.microsoft.com/en-us/azure/container-apps/jobs).
Keep this permission away from the public web app. Never accept images,
commands, Azure scopes, secret references or Terraform arguments from a
request. Protect the dispatcher as carefully as the runner because it can
start code under the runner identity.

### Web endpoints

| Endpoint                          | Responsibility                                                    |
| --------------------------------- | ----------------------------------------------------------------- |
| GET /login and GET /oidc/callback | Start Google login, verify callback and establish session         |
| POST /logout                      | Revoke session                                                    |
| GET /                             | Show all active Workspace previews with their creators            |
| POST /resolve                     | Resolve main or a PR to a source, revision and build status       |
| POST /previews                    | Accept a source and expected revision, recheck, persist and queue |
| GET /previews/:id                 | Poll status, safe failure reason and service URL                  |
| POST /previews/:id/destroy        | Record stop intent and queue cleanup idempotently                 |

### Google Workspace

Create an **Internal** Google OAuth web client under the opendefence.fi
Workspace organization. Register the exact HTTPS callback for the chosen
ORDER-Dev hostname. Store the client secret in Key Vault. Use a maintained
OIDC client, authorization code flow with PKCE, state and nonce, and scopes
`openid email`. The Google account picker may use `hd=opendefence.fi`.

Validate the signature with Google's discovery keys, issuer, audience, expiry
and nonce. Require verified email and the signed **hd** claim equal to
`opendefence.fi`. Reject absent or different hosted domains even if the
email suffix matches. Use the canonical Google issuer and subject as owner
identity. Email is display information. Use secure HttpOnly SameSite cookies,
CSRF protection on mutations and server-side authorization on every read
and write. All qualifying members can deploy. All qualifying members can see and remove
any active preview. Preserve the creator for quota accounting and record the
verified email of the first member requesting removal.

Google authenticates the preview portal. GitHub access uses a separate
read-only GitHub App. Azure calls use managed identities. If testers need
administrator access inside the deployed product, reuse the existing
owner-only signed code exchange separately. Never put admin codes in logs
or public links. See [Google's OIDC reference](https://developers.google.com/identity/openid-connect/reference).

## Resolve the source on the server

Accept exactly two request shapes. The UI supplies the expected SHA from
the last resolution. The dispatcher rechecks it before creating an operation.

```json
{ "source": "main", "expectedSha": "<displayed main SHA>" }
```

```json
{
  "source": "pr",
  "url": "https://github.com/pvarki/opendefence-platform/pull/123",
  "expectedSha": "<displayed PR head SHA>"
}
```

Use read-only GitHub App access with separate credentials for the web app
and dispatcher. Grant metadata,
contents and pull request read access, plus Actions or checks read access for
build verification. The dispatcher enforces the repository allowlist, permitted CI
publishers, package paths, Azure scopes and job parameters.

### Deploy main without a PR

1. Read `refs/heads/main` from the fixed repository
   `pvarki/opendefence-platform`. Use the exact commit even when it came
   from a direct push. No PR lookup is involved.
2. Find the CalVer tag pointing at that commit. The existing
   [tag workflow](https://github.com/pvarki/opendefence-platform/blob/471b1f02b29f60469a387f875e03d1bca7485953/.github/workflows/tag.yml)
   creates a tag on pushes to main and dispatches the
   [release workflow](https://github.com/pvarki/opendefence-platform/blob/471b1f02b29f60469a387f875e03d1bca7485953/.github/workflows/release.yml).
   It publishes online and offline Zarf packages and records OCI digests.
3. Select the signed **online** package from the matching release run.
   Verify the tag's commit, trusted publisher and registry digest. For
   example, `v2026.12.5` gives `DEPLOYMENT_POINTER=2026.12.5`. Store the
   commit, tag, workflow run and digest together. Never guess from the
   latest release or pass the literal string `main` to the version input.
4. If the matching release is still building, show **Build pending** and
   **Check again**. If it failed or has no matching artifact, show the
   workflow link and reason. Never silently deploy an older release.

### Deploy a PR

1. Parse HTTPS GitHub pull links locally. Accept the canonical path and common
   Files and Commits tabs, strip query and fragment, and reject credentials,
   custom ports, foreign hosts and malformed paths. Call only the fixed GitHub
   API origin. Never fetch the pasted URL.
2. Resolve the [PR](https://docs.github.com/en/rest/pulls/pulls). Verify its
   repository ID, number, open state, head repository and head SHA. Start
   with same-repository PRs. Reject forks and unsupported repositories.
3. Match a trusted CI result to the exact head. [GitHub PR workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows)
   often build a synthetic merge. Build the head explicitly for the first
   release. Reject a result for a different revision.
4. Select the package using the table below. Apply the same pending, failed
   and missing artifact behavior as main. Only a verified package can queue.

| PR source                                                                                       | Automatic selection                                                                                                |
| ----------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `pvarki/opendefence-platform`                                                                   | Online Zarf package built from that PR head                                                                        |
| Supported component such as `pvarki/python-rasenmaeher-api` or `pvarki/react-rasenmaeher-ui-v2` | A verified platform baseline plus only the component's CI image, packaged by a trusted workflow. Pin both digests. |
| Infrastructure, runner or unmapped repository                                                   | Unsupported. Never run PR-supplied infrastructure with the deployment identity.                                    |

The [platform PR workflow](https://github.com/pvarki/opendefence-platform/blob/471b1f02b29f60469a387f875e03d1bca7485953/.github/workflows/pull_request.yml)
currently tests a kind cluster and publishes a UI test image. Add a PR
package publisher. Bind its artifact to repository ID, PR number, head and
built SHA, workflow run ID and digest. Keep the publisher definition on a
protected revision and isolate PR builds from publishing credentials.
Never pass PR code the deployment identity, backend secrets or production data.

## One job contract for both sources

The [k8s bootstrap](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/userdata.tftpl) currently
uses a branch for TIP and a version-derived tag for ONLINE. Add a digest input
to ONLINE and verify the expected publisher for each source. Fetch and deploy
the exact verified digest. Retain the release version as metadata when present.
Avoid branch checkouts and PR-provided shell arguments.

The table lists the relevant inputs. The digest field is proposed work.

| Job input                                                 | Source                                                                                    |
| --------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `TERRAFORM_REPOSITORY`                                    | `terraform-k8s-deployment`                                                                |
| `DEPLOYMENT_TYPE`                                         | `ONLINE`                                                                                  |
| `DEPLOYMENT_PACKAGE_DIGEST`                               | Verified online package digest for main or PR                                             |
| `SUBSCRIPTION_ID`                                         | `3847d867-f225-4c32-9e3e-38573a7bc5fd`                                                    |
| `ZONE_RESOURCE_GROUP` / `ZONE_DNS_NAME`                   | `FDF-PVARKI-SOLUTION-static` / `solution.dev.pvarki.fi`                                   |
| `RESOURCE_GROUP_NAME_PREFIX`                              | Proposed `rg-k8s-preview`                                                                 |
| `DEPLOYMENT_NAME` / `WORKSPACE_NAME`                      | Reserved unique DNS label / `instance-<uuid>`                                             |
| `LEDGER_ACCOUNT` / `LEDGER_CONTAINER` / `STATE_CONTAINER` | `arkitfstate` / `deployment-operations` / `limsakone-state`                               |
| `ACTION` / `OPERATION_ID` / `MANUAL_RUN`                  | `create` or `destroy` / unique operation UUID / `false`                                   |
| Job ID, image, identity, secrets                          | Fixed ORDER-Dev job, trusted k8s runner digest, runner identity and ACA secret references |

Use the [PVARKI overlay](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/pipelines/org/PVARKI.yml)
for the remaining environment defaults. Keep the application artifact digest
and privileged Terraform runner digest separate.

## Lifecycle and recovery

Store the owner, source kind, repository ID, nullable PR number, immutable
revision, release tag if present, build ID, package digest, Terraform
repository, runner digest, DNS, workspace, state route,
status and stop intent. Store each create or destroy operation separately with
its immutable dispatch, run ID and result. Keep secrets out of both tables.

- Use separate active keys per owner for `main` and each `repo-id/pr-number`.
  Enforce uniqueness in PostgreSQL. Main and PR previews can coexist.
  Repeated clicks return the existing preview. To deploy a newer commit,
  destroy the existing preview first. No in-place update in the first version.
- Show Queued, Deploying, Starting, Ready, Removing, Removed or Needs attention.
  Check service readiness before offering Open. Preserve failed creates for
  cleanup. Reconcile ambiguous submissions through the ledger without reposting.
- Destroy from the saved deployment record even after main advances,
  a PR closes, a branch disappears or GitHub becomes unavailable. Keep the
  required runner and cleanup inputs available. A stop during create waits
  for a proven terminal result or safe fencing. Release the DNS name only
  after verified removal. Reject an empty destroy plan after a successful create.

## Delivery order and acceptance

1. **Login and resolution.** Configure Google and GitHub. Test wrong domains,
   missing hosted domain, replayed callback, foreign URLs, forks, changed
   revisions, missing artifacts and unauthorized access.
2. **Verify isolation.** Provision the three identities, two ACA apps, job and
   ledger. Test that the web identity cannot start a job or access either Blob
   container, the dispatcher cannot directly read state or manage target VMs,
   and the runner cannot read web secrets or submit jobs. Test that tampered
   queue inputs and duplicate execution claims fail before Terraform runs.
3. **Deploy main first.** Reuse the release publisher. Deploy with no PR input and verify the running revision in
   SOLUTION-Dev. Test a new main push during a build, a failed release,
   double-clicks, worker restart, lost start response and stop during create.
   Destroy after main advances and verify cleanup of VM, DNS and state lock.
4. **Platform PRs.** Publish a digest-bound preview package. Deploy it
   alongside main with distinct workspaces. Delete the branch, destroy the
   PR instance and confirm main still works.
5. **Component links.** Add API and UI mappings against a pinned baseline.
   Prove that only the intended image changes.

The optional Days field defaults to 30. Calculate the UTC cleanup date on
submission, store it on the preview and forward it as Terraform EXPIRES.
Preserve fi.fdf.pilvi.expires on individual preview resources for external
cleanup. Leave the persistent resource group and delegated DNS zone outside
this lifecycle. No portal expiry worker. Certificate lifetimes are independent.

The first release is complete when a Workspace member can deploy main or
a supported platform PR, open the exact build and remove it without GitHub
or Azure credentials, approval, mandatory date selection or operator intervention.
