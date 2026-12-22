resource "telescope_guardrail_override" "oncall" {
  resource_kind = "source"
  resource_name = telescope_source.app.slug
  subject_kind  = "user"
  subject_name  = "alice"

  max_concurrent_per_user = 30
  rate_per_user           = { requests = 0 }
  max_time_range          = "0s"
}

resource "telescope_guardrail_override" "exporter" {
  resource_kind = "connection"
  resource_name = telescope_connection.clickhouse.slug
  subject_kind  = "service_account"
  subject_name  = telescope_service_account.exporter.slug

  timeout       = "5m"
  bypass_shared = true
}
