#!/usr/bin/env bash
# Assemble the default runner or reproduce a same-repository PR locally.
set -euo pipefail
src=${1:-../terraform-k8s-deployment}
default=$(<scripts/terraform-k8s-deployment.rev)
rev=$default
if (( $# > 1 )); then
  [[ $# == 2 && $2 =~ ^([1-9][0-9]{0,8})@([0-9a-f]{40})$ ]] || {
    echo 'Expected PR_NUMBER@HEAD_SHA' >&2
    exit 1
  }
  pr=${BASH_REMATCH[1]}
  rev=${BASH_REMATCH[2]}
  head=$(gh pr view "$pr" --repo github.com/pvarki/terraform-k8s-deployment \
    --json state,isCrossRepository,headRefOid --jq 'select(.state == "OPEN" and .isCrossRepository == false) | .headRefOid')
  [[ $head == "$rev" ]] || { echo 'Expected an open same-repository PR at the selected commit.' >&2; exit 1; }
fi
dest=build/root
mkdir -p build
mkdir "$dest" || { echo 'Choose a clean build directory first.' >&2; exit 1; }
# The preview group is provisioned separately. No subscription-wide RG grants.
cat > "$dest/main.tf" <<'TF'
locals {
  DEPLOYMENT_NAME = var.DEPLOYMENT_NAME
  expires         = coalesce(var.EXPIRES, formatdate("YYYY-MM-DD", timeadd(plantimestamp(), "720h")))
}
data "azurerm_resource_group" "cluster" {
  name = "rg-k8s-preview-limsakone"
}
TF
cp terraform/expiry.tftest.hcl terraform/preview.tf terraform/preview.tftpl terraform/.terraform.lock.hcl "$dest/"
cat terraform/.terraform.lock.hcl terraform/talos/.terraform.lock.hcl > "$dest/talos.lock.hcl"
git -C "$src" show "$default:variables.tf" > "$dest/variables.tf"
git -C "$src" archive --prefix=deployment/ "$rev" -- '*.tf' | go run ./cmd/root
