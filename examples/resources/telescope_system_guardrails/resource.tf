resource "telescope_system_guardrails" "this" {
  api_rate_per_user = { requests = 6000, period = "1m" }
  mcp_rate_per_user = { requests = 600, period = "1m" }
}
