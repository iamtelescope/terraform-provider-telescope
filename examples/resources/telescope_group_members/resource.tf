resource "telescope_group_members" "ops" {
  group = telescope_group.ops.slug
  members = [
    { kind = "user", name = "alice" },
    { kind = "user", name = "bob" },
    { kind = "service_account", name = "deployer" },
  ]
}
