data "telescope_connection" "logs" {
  slug = "logs"
}

output "logs_password_is_set" {
  value = data.telescope_connection.logs.clickhouse.password_set
}
