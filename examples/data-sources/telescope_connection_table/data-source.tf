data "telescope_connection_table" "otel_logs" {
  connection_slug = "logs"
  database        = "otel"
  table           = "otel_logs"
}

output "columns" {
  value = [for c in data.telescope_connection_table.otel_logs.columns : "${c.name}: ${c.type}"]
}
