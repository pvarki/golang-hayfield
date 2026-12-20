# ACA deployment jobs for PVARKI and the island test

> Historical planning document. For the deployed Go service, follow the [current setup](../README.md) and [Dev inventory](https://github.com/pvarki/terraform-static-infra/pull/62). The access checks and proposed permissions below predate the dedicated vault, preview group and state container.

19 December 2026 · Engineering handoff · [Island job tracking](https://github.com/c5bravo/typescript-limsakone-server/issues/91)

**Host both Azure Container Apps (ACA) environments in FDF-PVARKI-ORDER-Dev.**
The regular job deploys instances into FDF-PVARKI-SOLUTION-Dev. The island job
runs inside the test VNet in ORDER-Dev and initially manages only a disposable
fixture. Keep identities, state stores and ledgers separate across environments.

For [simplified Limsakone](limsakone_pr_preview_plan.md), deploy three Go
commands with distinct user-assigned managed identities. Only the dispatcher
starts the job. The k8s-only preview service uses the deployment protocol
described below. The existing store's TypeScript settings and Miniwerk
migration steps apply only to that separate service.

The Azure checks below were read-only. Neither environment nor job exists yet.
The next step is to create the two runner identities, then have an RBAC
administrator grant access to their principal IDs. Start with a small job in
ORDER-Dev targeting SOLUTION-Dev. Repeat it over the island private endpoints
before attempting a full VM deployment.

## Verified inventory and proposed names

Tenant `292a87c5-55cf-4187-96c2-80c925155ac4`. Use explicit subscriptions.
The CLI default was SOLUTION-Dev during verification.

| Setting                                  | Regular deployment                                               | Island test                                                    |
| ---------------------------------------- | ---------------------------------------------------------------- | -------------------------------------------------------------- |
| ACA host subscription                    | FDF-PVARKI-ORDER-Dev · `a20cc10d-ef06-4cbf-a7f4-0fdbd84f989e`    | Same ORDER-Dev subscription                                    |
| Host resource group                      | Proposed `rg-pvarki-deployment-jobs`, West Europe                | Existing `rg-island-ca-test`, Sweden Central                   |
| Terraform target                         | FDF-PVARKI-SOLUTION-Dev · `3847d867-f225-4c32-9e3e-38573a7bc5fd` | ORDER-Dev, separate disposable resource group                  |
| Proposed runner identity                 | `id-pvarki-deployment-dev`                                       | `id-island-deployment-test`                                    |
| State account and container in ORDER-Dev | `arkitfstate/deliveries` in `FDF-PVARKI-ORDER-Dev-common`        | `stislandtfce2ee1d5/tfstate` in `rg-island-ca-test`            |
| Operation ledger                         | Create `deployment-operations` in `arkitfstate`                  | Create `deployment-operations` in `stislandtfce2ee1d5`         |
| Runner image registry                    | `arkidevcr-f5eggaemh3b7fva6.azurecr.io` in SOLUTION-Dev          | `acrislandcace2ee1d5.azurecr.io` in ORDER-Dev                  |
| Instance DNS                             | Public `solution.dev.pvarki.fi` in `FDF-PVARKI-SOLUTION-static`  | Private `private-island.opendefence.fi` in `rg-island-ca-test` |

Microsoft.App is registered in both subscriptions. ORDER-Dev reported 0 of 50
managed environments in each proposed region. This is an environment count.
Check consumption core quota and concurrent starts after creating each
environment. In North Europe, SOLUTION-Dev used 72 of 350 DADSv5 vCPUs and
24 of 1,000 standard public IPv4 addresses at inspection.

## What the VPN test established

The Mac used the VPN route to the private DNS resolver at `172.16.2.164`.
The storage and registry private endpoints were approved. Both services have
public network access disabled. Storage also disables shared keys.

| Host                                                | Private IP observed | Result from the Mac                                                                                |
| --------------------------------------------------- | ------------------- | -------------------------------------------------------------------------------------------------- |
| `acrislandcace2ee1d5.azurecr.io`                    | `172.16.2.70`       | HTTPS returned the expected anonymous 401. Authenticated catalog listing returned 57 repositories. |
| `acrislandcace2ee1d5.swedencentral.data.azurecr.io` | `172.16.2.69`       | DNS verified. Layer download remains untested.                                                     |
| `stislandtfce2ee1d5.blob.core.windows.net`          | `172.16.2.71`       | HTTPS reached the private IP. Entra Blob listing was denied.                                       |

No obvious Limsakone runner repository appeared in the island catalog. The
[image copy handoff](https://github.com/pvarki/terraform-static-infra/blob/0c3f8b92db9b57473b8b338d58c6f566e5ebd704/docs/azure_island_acr_image_copy_handoff.md)
covers the platform images. Copy the runner separately and record its destination
digest. Test image pulls and Blob leases from the job itself. The Mac's VPN
does not provide network connectivity to a hosted job.

The current operator is Contributor in both subscriptions. Entra Blob listing
also failed on `arkitfstate/deliveries`. The operator cannot list secrets in
`pvarki-shared-kv001`. These results describe the operator, not the future
runner. Three Azure DevOps service principals inherit Storage Blob Data
Contributor on the whole ORDER-Dev subscription, including island state.
Review that inherited access before claiming isolation. Private endpoints still
restrict the network path.

### Read-only checks to repeat

Run these in a shell with the VPN connected. Each Blob command prints only
a count of at most one result. A successful zero is valid for an empty container.

```bash
ORDER=a20cc10d-ef06-4cbf-a7f4-0fdbd84f989e
SOLUTION=3847d867-f225-4c32-9e3e-38573a7bc5fd
az account show --subscription "$ORDER" --query '[name,tenantId]' -o tsv
for host in acrislandcace2ee1d5.azurecr.io \
  acrislandcace2ee1d5.swedencentral.data.azurecr.io \
  stislandtfce2ee1d5.blob.core.windows.net; do
  dscacheutil -q host -a name "$host"   # macOS system resolver
done
az acr repository list --subscription "$ORDER" -n acrislandcace2ee1d5 --query 'length(@)'
az storage blob list --subscription "$ORDER" --auth-mode login \
  --account-name stislandtfce2ee1d5 -c tfstate --num-results 1 --query 'length(@)'
az storage blob list --subscription "$ORDER" --auth-mode login \
  --account-name arkitfstate -c deliveries --num-results 1 --query 'length(@)'
```

## Access request for the Azure administrator

The operator can provision resources but cannot write Azure role assignments.
Have an administrator with [role assignment rights](https://learn.microsoft.com/en-us/azure/role-based-access-control/role-assignments-cli)
make the grants below. Use each managed identity's **principal ID** for roles
and its **resource ID** for attaching it to ACA. Create the identities and
containers first. Grant job-scoped access after the job exists.

| Principal                                                                               | Grant                                                                               | Scope                                                                                                                                |
| --------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Each runner                                                                             | Storage Blob Data Contributor                                                       | Its own state and ledger containers, one assignment on each                                                                          |
| Each runner                                                                             | Reader                                                                              | Its own job, to read and verify its execution                                                                                        |
| Regular runner                                                                          | Container Registry Repository Reader                                                | `arkidevcr` uses ABAC. Restrict to the runner repositories where possible.                                                           |
| Island runner                                                                           | AcrPull                                                                             | `acrislandcace2ee1d5` uses legacy permissions                                                                                        |
| Each fixture runner                                                                     | Contributor                                                                         | Its own pre-created, disposable test resource group only                                                                             |
| Regular runner for full deployments                                                     | Contributor or equivalent custom role                                               | SOLUTION-Dev subscription. The current roots create and delete resource groups and update shared DNS. Review before widening access. |
| Regular runner for secret references                                                    | Secret Get                                                                          | `pvarki-shared-kv001` uses access policies. Have the vault owner review vault-wide access or use a dedicated vault.                  |
| Preview web app (`id-pvarki-preview-web`)                                               | Read its login, session and GitHub credentials, pull its image                      | No job start, ledger, state or deployment access                                                                                     |
| Preview dispatcher (`id-pvarki-preview-dispatcher`) or dedicated island test dispatcher | Container Apps Jobs Operator and Storage Blob Data Contributor                      | Its job and its ledger container respectively. Also grant access to its own verification credentials and image.                      |
| Provisioning principal                                                                  | Managed Identity Operator if assignment rights are missing                          | The identity attached to ACA                                                                                                         |
| Human tester, if needed                                                                 | Storage Blob Data Reader for inspection, Contributor for Terraform or ledger writes | Only the relevant containers. The operator does not need state access to start a job.                                                |

For a fixture that only uses local Terraform resources, skip target-resource
permissions. For a real resource test, pre-register providers and disable
automatic provider registration if the fixture runner has only group scope.
Keep the island runner away from the VPN, CA, shared network and state account
management plane. Avoid granting Contributor on the entire island resource group.

The island module already accepts `TFSTATE_PRINCIPAL_IDS` for the state
container. Preserve existing entries and add a separate grant for the ledger.
See [tfstate.tf](https://github.com/pvarki/terraform-static-infra/blob/0c3f8b92db9b57473b8b338d58c6f566e5ebd704/island-ca-test/tfstate.tf).
The existing DevOps service connection is an Entra application. A new
user-assigned identity needs its own grants.

Example for an administrator after provisioning the regular runner. Repeat
with the island account, group, state container and principal for the other job.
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

| Backend setting                          | Regular deployment        | Island test                                     |
| ---------------------------------------- | ------------------------- | ----------------------------------------------- |
| `TP_Deployment__JobId`                   | ORDER-Dev job resource ID | Island job resource ID in ORDER-Dev             |
| `TP_Deployment__SubscriptionId`          | SOLUTION-Dev UUID         | ORDER-Dev UUID                                  |
| `TP_Deployment__TenantId`                | Tenant UUID above         | Same                                            |
| `TP_Miniwerk__OperationStorageAccount`   | `arkitfstate`             | `stislandtfce2ee1d5`                            |
| `TP_Miniwerk__OperationStorageContainer` | `deployment-operations`   | `deployment-operations` in the other account    |
| `TP_Deployment__StateContainer`          | `deliveries`              | `tfstate`                                       |
| `TP_Miniwerk__DnsZone`                   | `solution.dev.pvarki.fi`  | Private DNS support required before real orders |

For the existing store, keep `REAL_DISPATCH_ENABLED=false` until the test
dispatcher passes. Configure `TP_Deployment__MiniwerkImage` and
`TP_Deployment__K8sImage` with distinct digests. Leave
`TP_Deployment__PlatformVersion` empty until enabling new k8s orders.
Keep all images needed for pending operations and cleanup.

### SOLUTION-Dev compatibility

- Match the [PVARKI pipeline overlay](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/pipelines/org/PVARKI.yml).
  Make `ZONE_RESOURCE_GROUP` configurable and set it to
  `FDF-PVARKI-SOLUTION-static`. The server currently sends a JOJAK value.
  Confirm the regular runner can read `azdo-k3s-pipeline-ghcr-user`,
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

### Island networking and packaging

- Add a dedicated `172.16.2.192/27` subnet delegated to
  `Microsoft.App/environments` for an internal workload profiles environment.
  Reserve `172.16.2.176/28` for PostgreSQL and leave `172.16.2.224/27` free.
  These ranges were unallocated at inspection. Recheck before applying.
  Reuse `vnet-island-ca-test`, its private DNS links and resolver.
- Define and test controlled outbound access for ACA platform dependencies,
  Entra and Azure Resource Manager. Check DNS, TLS and token refresh from a
  running replica. See [subnet requirements](https://learn.microsoft.com/azure/container-apps/custom-virtual-networks)
  and [outbound traffic controls](https://learn.microsoft.com/azure/container-apps/user-defined-routes).
- A private runner does not make the [k8s VM](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/vm.tf)
  private. The current root creates a separate VNet, public IP and public DNS.
  The [bootstrap](https://github.com/pvarki/terraform-k8s-deployment/blob/40c778e5b64f45e92fb1c3dbdff9096411690215/userdata.tftpl) downloads
  tools and uses GHCR. Miniwerk reads Git. Plan private routing, DNS records,
  private ACME and CA trust, mirrored tools and signed packages, and VM access
  to ACR before attempting an isolated instance. Keep the first fixture
  independent of PostgreSQL, the CA and Limsakone login.

## Test sequence and acceptance criteria

1. **Regular job.** Start a diagnostic image in ORDER-Dev. Verify managed
   identity, execution metadata and image pull. Run Terraform init, plan, apply
   and destroy against a unique fixture key and a disposable SOLUTION-Dev group.
   Verify the resource existed and is gone. Confirm the lock is released.
2. **Island job.** Repeat using only island storage and registry. Confirm the
   private addresses from inside ACA. Verify a Blob write, lease and release
   using Entra. Record outbound dependencies and check for public fallback.
3. **Recovery.** Lose the start response, restart the worker and confirm one
   execution claim. Interrupt a run, test a delayed claim after administrator
   retry and ensure a queued destroy waits. Run two independent workspaces in
   parallel and reject overlapping work on one workspace. Verify a missing
   run alone never releases the lock.
4. **Real deployments.** Use a disposable regular k8s instance. Check DNS,
   service health, JWT admin exchange and cleanup. Then test an explicitly
   designated legacy Miniwerk instance with its original state and DevOps
   access removed after recorded completion. An empty destroy plan after a
   successful create requires investigation. Keep the name reserved until
   removal is verified.
5. Record job and execution IDs, image digests, state keys, observed status,
   timing and cleanup evidence. Keep tokens, Terraform state and admin codes
   out of logs. Pause dispatch on failure, preserve the ledger and reconcile
   before another start. See [recovery](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/docs/recovery.md).

## Related changes

Follow [the runner rollout guide](https://github.com/c5bravo/typescript-limsakone-server/blob/1ac2e33fdb1e8182a581cf4a258dddbca4205229/docs/deployment-jobs.md)
for [#91](https://github.com/c5bravo/typescript-limsakone-server/issues/91) and
[#92](https://github.com/c5bravo/typescript-limsakone-server/issues/92).
The draft merge order is [k8s #48](https://github.com/pvarki/terraform-k8s-deployment/pull/48)
and its downstream sync, [Miniwerk #57](https://github.com/c5bravo/terraform-miniwerk-deployment/pull/57),
[server #93](https://github.com/c5bravo/typescript-limsakone-server/pull/93),
then [orderaca #19](https://github.com/c5bravo/terraform-orderaca-deployment/pull/19).
The island base is [static infra #59](https://github.com/pvarki/terraform-static-infra/pull/59).
These drafts have local and CI coverage. Live ACA deployment and recovery
remain unverified.
