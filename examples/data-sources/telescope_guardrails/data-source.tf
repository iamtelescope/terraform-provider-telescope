data "telescope_guardrails" "app" {
  resource_kind = "source"
  resource_name = "app"
}

output "app_timeout" {
  value = data.telescope_guardrails.app.timeout
}
