variable "PACKAGE_URL" {
  type      = string
  sensitive = true
}
variable "PACKAGE_SHA" {
  type = string
  validation {
    condition     = can(regex("^[a-f0-9]{64}$", var.PACKAGE_SHA))
    error_message = "Expected an archive SHA-256."
  }
}
variable "SIGNER" {
  type = string
}

variable "READINESS_ORIGIN" {
  type    = string
  default = "https://hayfield.dev.pvarki.fi"
  validation {
    condition     = can(regex("^https://[a-zA-Z0-9.-]+(:[0-9]+)?$", var.READINESS_ORIGIN))
    error_message = "Expected an HTTPS origin."
  }
}
variable "READINESS_ID" {
  type    = string
  default = ""
  validation {
    condition     = can(regex("^([a-f0-9-]{36})?$", var.READINESS_ID))
    error_message = "Expected a preview UUID."
  }
}
variable "READINESS_TOKEN" {
  type      = string
  default   = ""
  sensitive = true
  validation {
    condition     = can(regex("^([A-Z2-7]{26,})?$", var.READINESS_TOKEN))
    error_message = "Expected a base32 token."
  }
}

locals {
  node_userdata = base64encode(templatefile("${path.module}/preview.tftpl", {
    READINESS_ORIGIN        = var.READINESS_ORIGIN
    READINESS_ID            = var.READINESS_ID
    READINESS_TOKEN         = var.READINESS_TOKEN
    TIP                     = var.DEPLOYMENT_TYPE == "TIP"
    HEAD_SHA                = var.DEPLOYMENT_TYPE == "TIP" ? regex("^[a-f0-9]{40}$", var.DEPLOYMENT_POINTER) : ""
    YQ_VERSION              = var.YQ_VERSION
    HELM_VERSION            = var.HELM_VERSION
    TASK_VERSION            = var.TASK_VERSION
    DEPLOYMENT_DNS          = trimsuffix(azurerm_dns_a_record.node.fqdn, ".")
    LETSENCRYPT_ENVIRONMENT = var.LETSENCRYPT_ENVIRONMENT
    K3S_VERSION             = var.K3S_VERSION
    PACKAGE_URL             = base64encode(var.PACKAGE_URL)
    PACKAGE_SHA             = var.PACKAGE_SHA
    SIGNER                  = var.SIGNER
    EXTERNAL_JWT_PUBKEY_B64 = var.EXTERNAL_JWT_PUBKEY_B64
  }))
}
