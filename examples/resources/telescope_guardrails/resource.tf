resource "telescope_guardrails" "app" {
  resource_kind = "source"
  resource_name = telescope_source.app.slug

  timeout                 = "60s"
  max_time_range          = "720h"
  max_concurrent          = 40
  max_concurrent_per_user = 10
  rate_per_user           = { requests = 600, period = "1h" }
  max_streams_per_user    = 3
  max_stream_targets      = 50
}

resource "telescope_guardrails" "clickhouse" {
  resource_kind  = "connection"
  resource_name  = telescope_connection.clickhouse.slug
  timeout        = "2m"
  max_concurrent = 100
}
