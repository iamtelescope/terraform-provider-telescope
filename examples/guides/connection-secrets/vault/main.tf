terraform {
  required_version = ">= 1.11"

  required_providers {
    telescope = {
      source = "iamtelescope/telescope"
    }
    vault = {
      source  = "hashicorp/vault"
      version = ">= 4.7"
    }
  }
}

variable "slug" {
  type    = string
  default = "logs"
}

variable "clickhouse_host" {
  type    = string
  default = "clickhouse.internal"
}

variable "vault_mount" {
  type    = string
  default = "secret"
}

variable "vault_secret" {
  type    = string
  default = "telescope/clickhouse"
}

variable "password_version" {
  type    = number
  default = 1
}

ephemeral "vault_kv_secret_v2" "clickhouse" {
  mount = var.vault_mount
  name  = var.vault_secret
}

resource "telescope_connection" "logs" {
  slug = var.slug
  name = "Logs"

  clickhouse = {
    host        = var.clickhouse_host
    port        = 8443
    user        = "telescope"
    ssl         = true
    verify      = true
    password_wo = ephemeral.vault_kv_secret_v2.clickhouse.data["password"]
  }

  secrets_wo_version = var.password_version
}
