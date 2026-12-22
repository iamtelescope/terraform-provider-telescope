data "telescope_grantable_roles" "prod" {
  resource_kind = "connection"
  resource_name = "prod"
}

check "provider_can_grant_viewer" {
  assert {
    condition     = contains([for r in data.telescope_grantable_roles.prod.roles : r.role if r.grantable], "tlsc-viewer")
    error_message = "The token of the provider cannot grant tlsc-viewer on connection prod."
  }
}
