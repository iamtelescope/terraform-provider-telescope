resource "telescope_role_binding" "ops_on_prod" {
  resource_kind = "connection"
  resource_name = "prod"
  subject_kind  = "group"
  subject_name  = telescope_group.ops.slug
  role          = "tlsc-viewer"
}

resource "telescope_role_binding" "auditor" {
  resource_kind = "global"
  subject_kind  = "user"
  subject_name  = "carol"
  role          = "tlsc-auditor"
}
