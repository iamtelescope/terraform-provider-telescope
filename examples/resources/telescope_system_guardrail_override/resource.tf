resource "telescope_system_guardrail_override" "ci" {
  subject_kind = "service_account"
  subject_name = telescope_service_account.ci.slug

  api_rate_per_user = { requests = 0 }
  mcp_rate_per_user = { requests = 100, period = "1m" }
}
