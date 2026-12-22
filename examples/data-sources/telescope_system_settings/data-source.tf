data "telescope_system_settings" "this" {}

output "mcp_access" {
  value = data.telescope_system_settings.this.mcp_access
}
