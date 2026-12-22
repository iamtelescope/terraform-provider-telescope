resource "telescope_role_bindings" "prod" {
  resource_kind = "connection"
  resource_name = "prod"
  bindings = [
    { subject_kind = "group", subject_name = telescope_group.ops.slug, role = "tlsc-owner" },
    { subject_kind = "user", subject_name = "alice", role = "tlsc-viewer" },
    { subject_kind = "service_account", subject_name = "deployer", role = telescope_role.reader.slug },
  ]
}
