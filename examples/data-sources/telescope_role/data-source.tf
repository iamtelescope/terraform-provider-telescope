data "telescope_role" "viewer" {
  kind = "connection"
  slug = "tlsc-viewer"
}

output "viewer_permissions" {
  value = data.telescope_role.viewer.permissions
}
