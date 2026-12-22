data "telescope_group_members" "ops" {
  group = "ops"
}

output "ops_users" {
  value = [for m in data.telescope_group_members.ops.members : m.name if m.kind == "user"]
}
