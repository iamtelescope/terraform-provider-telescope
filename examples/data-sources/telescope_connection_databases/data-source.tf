data "telescope_connection_databases" "logs" {
  connection_slug = "logs"
}

output "databases" {
  value = data.telescope_connection_databases.logs.databases
}
