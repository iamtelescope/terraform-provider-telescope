data "telescope_system_guardrails" "this" {}

output "api_rate" {
  value = data.telescope_system_guardrails.this.api_rate_per_user
}
