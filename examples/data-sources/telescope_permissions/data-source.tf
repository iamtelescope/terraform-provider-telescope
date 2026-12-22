data "telescope_permissions" "source" {
  kind = "source"
}

output "source_permissions" {
  value = [for p in data.telescope_permissions.source.permissions : p.name]
}
