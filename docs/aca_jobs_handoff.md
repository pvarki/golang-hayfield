# ACA deployment jobs for PVARKI

> Historical planning document. For the deployed Go service, follow the [current setup](operations.md#setup) and [Dev inventory](https://github.com/pvarki/terraform-static-infra/pull/62). The access checks and proposed permissions below predate the dedicated vault, preview group and state container.

19 December 2026 · Engineering handoff

Host the Azure Container Apps (ACA) environment in FDF-PVARKI-ORDER-Dev.
The job deploys instances into FDF-PVARKI-SOLUTION-Dev.

For [Hayfield](hayfield_pr_preview_plan.md), deploy three Go
commands with distinct user-assigned managed identities. Only the dispatcher
starts the job. The k8s-only preview service uses the deployment protocol
described below. The existing store's TypeScript settings and Miniwerk
migration steps apply only to that separate service.

The initial Azure checks were read-only. Create the runner identity.
Ask an RBAC administrator to grant access to its principal ID.
Start with a small job in ORDER-Dev targeting SOLUTION-Dev.

## Verified inventory and proposed names

Tenant `292a87c5-55cf-4187-96c2-80c925155ac4`. Use explicit subscriptions.
The CLI default was SOLUTION-Dev during verification.

| Setting                                  | Deployment                                                       |
| ---------------------------------------- | ---------------------------------------------------------------- |
| ACA host subscription                    | FDF-PVARKI-ORDER-Dev · `a20cc10d-ef06-4cbf-a7f4-0fdbd84f989e`    |
| Host resource group                      | Proposed `rg-pvarki-deployment-jobs`, West Europe                |
| Terraform target                         | FDF-PVARKI-SOLUTION-Dev · `3847d867-f225-4c32-9e3e-38573a7bc5fd` |
| Proposed runner identity                 | `id-pvarki-deployment-dev`                                       |
| State account and container in ORDER-Dev | `arkitfstate/deliveries` in `FDF-PVARKI-ORDER-Dev-common`        |
| Operation ledger                         | Create `deployment-operations` in `arkitfstate`                  |
| Runner image registry                    | `arkidevcr-f5eggaemh3b7fva6.azurecr.io` in SOLUTION-Dev          |
| Instance DNS                             | Public `solution.dev.pvarki.fi` in `FDF-PVARKI-SOLUTION-static`  |

Microsoft.App is registered in both subscriptions.
Check the core quota and concurrent starts after you create the environment.
At inspection, SOLUTION-Dev used 72 of 350 DADSv5 vCPUs and
24 of 1,000 standard public IPv4 addresses in North Europe.

## Access request for the Azure administrator

The operator can provision resources but cannot write Azure role assignments.
Have an administrator with [role assignment rights](https://learn.microsoft.com/en-us/azure/role-based-access-control/role-assignments-cli)
make the grants below. Use each managed identity's **principal ID** for roles
and its **resource ID** for attaching it to ACA. Create the identities and
containers first. Grant job-scoped access after the job exists.

| Principal                                           | Grant                                                                               | Scope                                                                                                                                |
| --------------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Runner                                              | Storage Blob Data Contributor                                                       | Its own state and ledger containers, one assignment on each                                                                          |
| Runner                                              | Reader                                                                              | Its own job, to read and verify its execution                                                                                        |
| Runner                                              | Container Registry Repository Reader                                                | `arkidevcr` uses ABAC. Restrict to the runner repositories where possible.                                                           |
| Fixture runner                                      | Contributor                                                                         | Its own pre-created, disposable test resource group only                                                                             |
| Runner for full deployments                         | Contributor or equivalent custom role                                               | SOLUTION-Dev subscription. The current roots create and delete resource groups and update shared DNS. Review before widening access. |
| Runner for secret references                        | Secret Get                                                                          | `pvarki-shared-kv001` uses access policies. Have the vault owner review vault-wide access or use a dedicated vault.                  |
| Preview web app (`id-pvarki-preview-web`)           | Read its login, session and GitHub credentials, pull its image                      | No job start, ledger, state or deployment access                                                                                     |
| Preview dispatcher (`id-pvarki-preview-dispatcher`) | Container Apps Jobs Operator and Storage Blob Data Contributor                      | Its job and its ledger container respectively. Also grant access to its own verification credentials and image.                      |
| Provisioning principal                              | Managed Identity Operator if assignment rights are missing                          | The identity attached to ACA                                                                                                         |
| Human tester, if needed                             | Storage Blob Data Reader for inspection, Contributor for Terraform or ledger writes | Only the relevant containers. The operator does not need state access to start a job.                                                |

For a fixture that only uses local Terraform resources, skip target-resource
permissions. For a real resource test, pre-register providers and disable
automatic provider registration if the fixture runner has only group scope.
The existing DevOps service connection is an Entra application. A new
user-assigned identity needs its own grants.

Use this example after you provision the runner.
Use Terraform for grants already managed there.

```bash
ORDER=a20cc10d-ef06-4cbf-a7f4-0fdbd84f989e
RUNNER=$(az identity show --subscription "$ORDER" -g rg-pvarki-deployment-jobs \
  -n id-pvarki-deployment-dev --query principalId -o tsv)
ACCOUNT=$(az storage account show --subscription "$ORDER" \
  -g FDF-PVARKI-ORDER-Dev-common -n arkitfstate --query id -o tsv)
for container in deliveries deployment-operations; do
  az role assignment create --subscription "$ORDER" \
    --assignee-object-id "${RUNNER:?missing principal}" --assignee-principal-type ServicePrincipal \
    --role 'Storage Blob Data Contributor' \
    --scope "${ACCOUNT:?missing storage account}/blobServices/default/containers/$container"
done
```

**Treat job-start permission as privileged.** A caller can override the
execution template and run code with the job identity. Limit who can start
or edit the job and who can publish images. See [ACA job permissions](https://learn.microsoft.com/en-us/azure/container-apps/jobs)
and [ACR managed identity roles](https://learn.microsoft.com/en-us/azure/container-registry/container-registry-authentication-managed-identity).

## Implementation work

### Shared runner and dispatcher

1. Extract the manual job from [the JOJAK platform root](https://github.com/c5bravo/terraform-orderaca-deployment/blob/9ab4b6d29a26b32033e155c509e5a49d8e9320b5/aca/platform/deployment-job.tf)
   into a reusable module or standalone root. Parameterize subscription, region,
   environment, registry and image allowlist, identities, vault and secret names.
   The current root pins JOJAK resources. Do not apply it directly to PVARKI.
   Start with one replica, no automatic retries, a 7,200 second timeout and a
   digest-pinned Linux AMD64 image. Use separate Terraform state for the host
   infrastructure and instance deployments.
2. Attach one identity per workload. For the Go service, the web app submits
   requests via PostgreSQL. The dispatcher uses its own identity to start
   the job and records the runner identity in the request. The runner uses
   its attached identity for Terraform. The current store's
   [provider](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/src/Backend/src/providers.ts) passes
   the same `TP_Deployment__IdentityResourceId` to the runner that the backend
   uses for Azure calls, Entra and email. Add a separate runner identity setting.
   Keep the job resource ID in ORDER-Dev even when the target is SOLUTION-Dev.
3. Build and publish the three Go images separately. Bundle the reviewed
   k8s root and pinned Terraform tools only in the Go runner. The existing
   store's [build workflow](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/.github/workflows/deployment-job.yml)
   currently checks out c5bravo repositories. Its read token
   `TERRAFORM_REPOSITORIES_READ_TOKEN` was absent from the repository and
   available organization secrets. Provide read access to reviewed commits,
   or build from approved PVARKI sources with separate credentials. Verify the
   provider lock file, offline init and final registry digest for each image.
4. For the first test use a small fixture with a unique state key. A plain ACA
   start can test networking with a diagnostic image. The production runner
   requires a complete execution template, saved request, workspace reservation
   and conditional claim. Use a test dispatcher for that phase. A portal start
   with the default template cannot validate the protocol.

The following configuration names belong to the existing store. Use the
environment values as references for the Go dispatcher and runner.

| Backend setting                          | Deployment                |
| ---------------------------------------- | ------------------------- |
| `TP_Deployment__JobId`                   | ORDER-Dev job resource ID |
| `TP_Deployment__SubscriptionId`          | SOLUTION-Dev UUID         |
| `TP_Deployment__TenantId`                | Tenant UUID above         |
| `TP_Miniwerk__OperationStorageAccount`   | `arkitfstate`             |
| `TP_Miniwerk__OperationStorageContainer` | `deployment-operations`   |
| `TP_Deployment__StateContainer`          | `deliveries`              |
| `TP_Miniwerk__DnsZone`                   | `solution.dev.pvarki.fi`  |

For the existing store, keep `REAL_DISPATCH_ENABLED=false` until the test
dispatcher passes. Configure `TP_Deployment__MiniwerkImage` and
`TP_Deployment__K8sImage` with distinct digests. Leave
`TP_Deployment__PlatformVersion` empty until enabling new k8s orders.
Keep all images needed for pending operations and cleanup.

### SOLUTION-Dev compatibility

- Match the [PVARKI pipeline overlay](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/pipelines/org/PVARKI.yml).
  Make `ZONE_RESOURCE_GROUP` configurable and set it to
  `FDF-PVARKI-SOLUTION-static`. The server currently sends a JOJAK value.
  Confirm the runner can read `azdo-k3s-pipeline-ghcr-user`,
  `azdo-k3s-pipeline-ghcr-token` and `miniwerk-jwt-public-key`. Agree on the
  SSH public key source. Avoid relying on JOJAK secret names.
- Port the managed identity switch to upstream PVARKI Miniwerk if building
  from that source. Its provider still forces OIDC. Compare tracker registration,
  expiration, webhook and cleanup steps before retiring DevOps. The job runner
  does not implement the complete PVARKI tracker workflow.
- Preserve `<RESOURCE_GROUP_NAME_PREFIX>/<WORKSPACE_NAME>.tfstate`. Inventory
  each existing deployment's repository, prefix, workspace, DNS and subscription.
  The server's legacy fallback is JOJAK-specific. Do not use it to infer PVARKI
  state. Explicitly map old deployments or leave cleanup with the old pipeline.
  A new ledger cannot serialize work with an independent DevOps pipeline.
  Drain or fence old writers per workspace before transferring ownership.

## Test sequence and acceptance criteria

1. **Job.** Start a diagnostic image in ORDER-Dev. Verify managed
   identity, execution metadata and image pull. Run Terraform init, plan, apply
   and destroy against a unique fixture key and a disposable SOLUTION-Dev group.
   Verify the resource existed and is gone. Confirm the lock is released.
2. **Recovery.** Lose the start response, restart the worker and confirm one
   execution claim. Interrupt a run, test a delayed claim after administrator
   retry and ensure a queued destroy waits. Run two independent workspaces in
   parallel and reject overlapping work on one workspace. Verify a missing
   run alone never releases the lock.
3. **Real deployments.** Use a disposable k8s instance. Check DNS,
   service health, JWT admin exchange and cleanup. Then test an explicitly
   designated legacy Miniwerk instance with its original state and DevOps
   access removed after recorded completion. An empty destroy plan after a
   successful create requires investigation. Keep the name reserved until
   removal is verified.
4. Record job and execution IDs, image digests, state keys, observed status,
   timing and cleanup evidence. Keep tokens, Terraform state and admin codes
   out of logs. Pause dispatch on failure, preserve the ledger and reconcile
   before another start. See [recovery](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/docs/recovery.md).

## Related changes

Follow [the runner rollout guide](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/docs/deployment-jobs.md)
for [#92](https://github.com/c5bravo/typescript-limsakone-server/issues/92).
The draft merge order is [k8s #48](https://github.com/pvarki/terraform-k8s-deployment/pull/48)
and its downstream sync, [Miniwerk #57](https://github.com/c5bravo/terraform-miniwerk-deployment/pull/57),
[server #93](https://github.com/c5bravo/typescript-limsakone-server/pull/93),
then [orderaca #19](https://github.com/c5bravo/terraform-orderaca-deployment/pull/19).
These drafts have local and CI coverage. Live ACA deployment and recovery
remain unverified.
