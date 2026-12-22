data "telescope_role_bindings" "prod" {
  resource_kind = "connection"
  resource_name = "prod"
}

output "granted_by_hand" {
  value = [for b in data.telescope_role_bindings.prod.bindings : "${b.subject_kind}:${b.subject_name} ${b.role}" if b.managed_by == ""]
}
