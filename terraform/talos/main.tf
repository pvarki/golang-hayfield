# Preload the module used by Talos PRs. The runner cannot download modules.
module "talos" {
  source = "git::https://github.com/pvarki/talos-azure-base.git//modules/talos-single-node?ref=731c011bdb1d9198f2044c9f7997ae9597565c07"
}
