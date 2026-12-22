data "telescope_server_version" "this" {}

output "telescope_version" {
  value = data.telescope_server_version.this.version
}
