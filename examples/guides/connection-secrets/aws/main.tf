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
