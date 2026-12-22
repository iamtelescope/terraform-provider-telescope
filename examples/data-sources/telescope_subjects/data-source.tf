data "telescope_subjects" "groups" {
  kind = "group"
}

output "groups" {
  value = { for s in data.telescope_subjects.groups.subjects : s.name => s.display_name }
}
