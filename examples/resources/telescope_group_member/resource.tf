resource "telescope_group_member" "alice" {
  group       = telescope_group.ops.slug
  member_kind = "user"
  member_name = "alice"
}

resource "telescope_group_member" "deployer" {
  group       = telescope_group.ops.slug
  member_kind = "service_account"
  member_name = "deployer"
}
