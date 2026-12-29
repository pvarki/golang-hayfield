mock_provider "azurerm" {
  mock_data "azurerm_resource_group" {
    defaults = {
      name     = "rg-k8s-preview-limsakone"
      location = "northeurope"
    }
  }
}

variables {
  DEPLOYMENT_NAME = "happy-goat"
  GHCR_USER       = ""
  GHCR_TOKEN      = ""
  PACKAGE_URL     = "https://example.invalid"
  PACKAGE_SHA     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  SIGNER          = "test"
}

run "default_expiry" {
  command = plan
  assert {
    condition     = keys(azurerm_network_security_rule.public) == keys(local.public_ingress) && contains(azurerm_network_security_rule.public["tak"].destination_port_ranges, "8443") && contains(azurerm_network_security_rule.ssh.destination_port_ranges, "22") && length(azurerm_network_security_rule.admin) == 0
    error_message = "Keep upstream public services and SSH without opening the Kubernetes API by default."
  }
  assert {
    condition     = local.expires == formatdate("YYYY-MM-DD", timeadd(plantimestamp(), "720h"))
    error_message = "Preview expiration must be 30 days after planning."
  }
}

run "explicit_expiry" {
  command = plan
  variables {
    EXPIRES = "2030-01-19"
  }
  assert {
    condition = alltrue([for r in concat([
      azurerm_linux_virtual_machine.node,
      azurerm_managed_disk.node,
      azurerm_network_interface.node,
      azurerm_public_ip.node,
      azurerm_virtual_network.cluster,
      azurerm_network_security_group.cluster,
      azurerm_dns_a_record.node,
      azurerm_dns_a_record.mtls
      ], azurerm_dns_a_record.services, azurerm_dns_a_record.mtls_services) :
    r.tags["fi.fdf.pilvi.expires"] == var.EXPIRES && r.tags["limsakone-preview"] == "true"])
    error_message = "All taggable preview resources must keep both expiry and preview tags."
  }
}

run "enrollment_public_key" {
  command = plan
  override_resource {
    override_during = plan
    target          = azurerm_dns_a_record.node
    values          = { fqdn = "happy-goat.solution.dev.pvarki.fi." }
  }
  variables {
    READINESS_ID            = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
    READINESS_TOKEN         = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
    EXTERNAL_JWT_PUBKEY_B64 = base64encode("-----BEGIN PUBLIC KEY-----\nfixture\n-----END PUBLIC KEY-----\n")
  }
  assert {
    condition     = strcontains(base64decode(local.node_userdata), "readiness/${var.READINESS_ID}") && strcontains(base64decode(local.node_userdata), "Bearer ${var.READINESS_TOKEN}")
    error_message = "The VM must report readiness for its own preview."
  }
  assert {
    condition     = strcontains(base64decode(local.node_userdata), "package verify package.tar.zst") && !strcontains(base64decode(local.node_userdata), "task --yes")
    error_message = "Main must verify its signed package without building PR source."
  }
  assert {
    condition     = strcontains(base64decode(azurerm_linux_virtual_machine.node.user_data), ",LETSENCRYPT_ENVIRONMENT=production,UI_THEME=fdf,EXTERNAL_JWT_PUBKEY_B64=${var.EXTERNAL_JWT_PUBKEY_B64}\n")
    error_message = "The preview VM must pass the public key to the Zarf deployment."
  }
}

run "tip" {
  command = plan
  override_resource {
    override_during = plan
    target          = azurerm_dns_a_record.node
    values          = { fqdn = "happy-goat.solution.dev.pvarki.fi." }
  }
  variables {
    LETSENCRYPT_ENVIRONMENT = "staging"
    DEPLOYMENT_TYPE         = "TIP"
    DEPLOYMENT_POINTER      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
    SIGNER                  = ""
  }
  assert {
    condition     = alltrue([for expected in ["LETSENCRYPT_ENVIRONMENT=staging,", "TASK_X_REMOTE_TASKFILES=1 task --yes zarf:package:cloud ZARF_CONNECTED=true", var.DEPLOYMENT_POINTER, "package deploy package.tar.zst --connected", "sha256sum -c"] : strcontains(base64decode(local.node_userdata), expected)]) && !strcontains(base64decode(local.node_userdata), "package verify")
    error_message = "TIP must check the pinned source, build online and deploy connected."
  }
}
