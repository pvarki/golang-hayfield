#!/usr/bin/env bash
# Assemble the reviewed infrastructure only. Never accept a revision from a preview.
set -euo pipefail
src=${1:-../terraform-k8s-deployment}
rev=$(<scripts/terraform-k8s-deployment.rev)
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
for file in providers variables vm vnet; do
  git -C "$src" show "$rev:$file.tf" | sed '
    s/azurerm_resource_group.cluster/data.azurerm_resource_group.cluster/g
    s/resource_provider_registrations = "legacy"/resource_provider_registrations = "none"/
    /"fi.fdf.pilvi.expires" : local.expires/i\
    "limsakone-preview" = "true"
    /create_option.*= "Empty"/a\
  tags = { "fi.fdf.pilvi.expires" = local.expires, "limsakone-preview" = "true" }
  ' > "$dest/$file.tf"
done
cp terraform/expiry.tftest.hcl terraform/preview.tf terraform/preview.tftpl terraform/.terraform.lock.hcl "$dest/"
