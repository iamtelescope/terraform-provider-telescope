data "telescope_current_identity" "this" {}

check "provider_can_create_connections" {
  assert {
    condition     = contains(data.telescope_current_identity.this.permissions, "global_create_connection")
    error_message = "The token of the provider cannot create connections."
  }
}
