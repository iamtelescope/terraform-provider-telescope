terraform {
  required_version = ">= 1.11"

  required_providers {
    telescope = {
      source = "iamtelescope/telescope"
    }
    time = {
      source  = "hashicorp/time"
      version = ">= 0.9"
    }
    vault = {
      source  = "hashicorp/vault"
      version = ">= 5.0"
    }
  }
}

resource "telescope_service_account" "shipper" {
  slug        = "log-shipper"
  description = "Ships the logs of the applications"
}

resource "telescope_role_binding" "shipper" {
  resource_kind = "source"
  resource_name = "app-logs"
  subject_kind  = "service_account"
  subject_name  = telescope_service_account.shipper.slug
  role          = "tlsc-user"
}

resource "time_rotating" "shipper" {
  rotation_days = 30
}

resource "telescope_service_account_token" "shipper" {
  service_account = telescope_service_account.shipper.slug
  slug_prefix     = "shipper"
  name            = "Log shipper"
  expire_time     = timeadd(time_rotating.shipper.rfc3339, "1080h")

  scopes = [{
    kind        = "source"
    name        = "app-logs"
    permissions = ["read", "use"]
  }]

  depends_on = [telescope_role_binding.shipper]

  lifecycle {
    create_before_destroy = true
    replace_triggered_by  = [time_rotating.shipper]
  }
}

resource "vault_kv_secret_v2" "shipper" {
  mount = "secret"
  name  = "log-shipper/telescope"

  data_json_wo = jsonencode({
    token = telescope_service_account_token.shipper.secret
  })
  data_json_wo_version = time_rotating.shipper.unix
}

check "one_shipper_token" {
  data "telescope_service_account_tokens" "shipper" {
    service_account = telescope_service_account.shipper.slug
  }

  assert {
    condition = alltrue([
      for t in data.telescope_service_account_tokens.shipper.tokens :
      t.slug == telescope_service_account_token.shipper.slug
      if startswith(t.slug, "shipper")
    ])
    error_message = "An old token of the log shipper still exists."
  }
}
