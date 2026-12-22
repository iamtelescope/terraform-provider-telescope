data "telescope_connection_tables" "logs" {
  connection_slug = "logs"
  database        = "otel"
}

output "tables" {
  value = data.telescope_connection_tables.logs.tables
}
