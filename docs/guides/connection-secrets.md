---
page_title: "Connection secrets from Vault or AWS Secrets Manager"
subcategory: "Guides"
description: |-
  Give a connection its password from a secret store without the password ever entering the Terraform state.
---

# Connection secrets from Vault or AWS Secrets Manager

The passwords, tokens and keys of a `telescope_connection` are write-only arguments: `password_wo`, `client_cert_key_wo`, `token_wo`, `client_key_data_wo` and `content_wo`. Terraform sends them to Telescope during apply and does not keep them in the state or in a saved plan.

A write-only argument takes its value from an ephemeral resource. Read the secret with the ephemeral resource of your secret store, not with its data source: a data source keeps its whole result, the secret too, in the state. An ephemeral resource gives the value to this run only.

## HashiCorp Vault

The `vault_kv_secret_v2` ephemeral resource reads a KV version 2 secret. The `hashicorp/vault` provider reads its address and token from `VAULT_ADDR` and `VAULT_TOKEN`.

```terraform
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
```

## AWS Secrets Manager

The `aws_secretsmanager_secret_version` ephemeral resource reads a secret of AWS Secrets Manager. In this example the secret is JSON with a `password` key.

```terraform
terraform {
  required_version = ">= 1.11"

  required_providers {
    telescope = {
      source = "iamtelescope/telescope"
    }
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.83"
    }
  }
}

variable "password_version" {
  type    = number
  default = 1
}

ephemeral "aws_secretsmanager_secret_version" "clickhouse" {
  secret_id = "telescope/clickhouse"
}

locals {
  clickhouse = jsondecode(ephemeral.aws_secretsmanager_secret_version.clickhouse.secret_string)
}

resource "telescope_connection" "logs" {
  slug = "logs"
  name = "Logs"

  clickhouse = {
    host        = "clickhouse.internal"
    port        = 8443
    user        = "telescope"
    ssl         = true
    verify      = true
    password_wo = local.clickhouse.password
  }

  secrets_wo_version = var.password_version
}
```

## A new password

Terraform cannot see a change of a write-only value, so it does not send a new password from the secret store on its own. When the password changes in the store, increase `secrets_wo_version`: the plan shows the change, and apply sends every secret that is set in the configuration again.

The provider sees a secret that someone changed in Telescope outside Terraform: each secret has a revision that changes with each write. The plan then gives a warning and a diff, and apply sends the value from the configuration again.

## Leave a secret out or clear it

- A secret that the configuration leaves out is not touched: Telescope keeps what it has, and the provider does not watch it.
- An empty string, such as `password_wo = ""`, clears the secret in Telescope.
- When the address of a connection changes (for example `host`, `port`, `ssl` or `server`), Telescope needs every stored secret again, so that a secret never goes to a new address without a decision. A secret that is stored but not in the configuration then stops the plan with an error.
