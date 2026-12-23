---
page_title: "Token rotation"
subcategory: "Guides"
description: |-
  Replace the token of a service account on a schedule, give the new token to its consumer first, then delete the old one.
---

# Token rotation

A token of Telescope cannot be changed: any change to a `telescope_service_account_token` or a `telescope_token` makes a new token. Rotation uses this:

1. `time_rotating` from the `hashicorp/time` provider marks the date of the next rotation. When it passes, `replace_triggered_by` replaces the token.
2. `slug_prefix` gives each generation of the token a new slug. Two tokens of one owner cannot have the same slug, so without it the new token cannot exist next to the old one.
3. `create_before_destroy` makes the new token first. Terraform then gives it to the consumers, and only then deletes the old token.
4. `expire_time` some days after the rotation date is a safety net: if a rotation does not run, the old token still stops working.

A scoped token cannot do more than its owner, so the example first gives the service account a role on the source. `depends_on` keeps this order.

```terraform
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
```

## Switch the consumers

Give the token to its consumers in the same configuration, so that Terraform changes them before it deletes the old token. The example writes the token to Vault with the write-only `data_json_wo` argument, so the token does not go into the state of the Vault resource too. The value of `telescope_service_account_token` itself is in the state: protect the state.

A consumer that reads the token only when it starts keeps the old one until it restarts. Restart it in the same run, or give it time: delete the old token in a second run, or give the old token an `expire_time` that leaves this time.

## Check that the old token no longer works

After apply, the old token is deleted and Telescope refuses it. The `check` block in the example lists the tokens of the service account and fails when a token with the same prefix other than the current one still exists, for example after a run that stopped half way.

To see it from the side of a client, call Telescope with the old token: `telescopectl` gives an error that the server refused the token.

## A run that stops half way

If the run stops after the new token is made and before the old one is deleted, both tokens work. The next apply deletes the old one: Terraform keeps it in the state as deposed until then.
