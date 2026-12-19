#!/usr/bin/env bash
# Assemble the reviewed infrastructure only. Never accept a revision from a preview.
set -euo pipefail
src=${1:-../terraform-k8s-deployment}
rev=40c778e5b64f45e92fb1c3dbdff9096411690215
dest=build/root
mkdir -p build
mkdir "$dest" || { echo 'Choose a clean build directory first.' >&2; exit 1; }
for file in main providers variables vm vnet; do
  git -C "$src" show "$rev:$file.tf" | sed 's/"fi.fdf.pilvi.expires" : local.expires/"limsakone-preview" = "true"/' > "$dest/$file.tf"
done
cp terraform/preview.tf terraform/preview.tftpl terraform/.terraform.lock.hcl "$dest/"
