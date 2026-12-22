data "telescope_group" "ops" {
  slug = "ops"
}

output "ops_from_oidc" {
  value = data.telescope_group.ops.oidc_managed
}
