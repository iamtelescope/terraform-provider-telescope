resource "telescope_source" "app" {
  slug            = "app"
  name            = "App logs"
  description     = "Logs of the web application"
  connection_slug = telescope_connection.clickhouse.slug

  clickhouse = {
    database        = "logs"
    table           = "app"
    time_column     = "timestamp"
    date_column     = "date"
    severity_column = "level"

    columns = {
      timestamp = { type = "DateTime64(3)" }
      date      = { type = "Date" }
      level     = { type = "LowCardinality(String)", autocomplete = true, facet = true }
      service   = { type = "LowCardinality(String)", facet = true, description = "The service that wrote the line" }
      message   = { type = "String", display_name = "Message" }
    }
    default_chosen_columns = ["level", "service", "message"]

    scope = [
      { column = "service", required = true, list = ["api", "worker"] },
    ]

    graph_window           = "1h"
    graph_parallel_queries = 4
  }
}

resource "telescope_source" "orders" {
  slug            = "orders"
  name            = "Orders"
  connection_slug = telescope_connection.clickhouse.slug
  type            = "generic"

  clickhouse = {
    database = "shop"
    table    = "orders"
    columns = {
      id    = { type = "UInt64" }
      total = { type = "Decimal(10, 2)" }
    }
    default_chosen_columns = ["id", "total"]
  }
}

resource "telescope_source" "containers" {
  slug            = "containers"
  name            = "Containers"
  connection_slug = telescope_connection.docker.slug

  docker = {
    column_descriptions = { body = "The log line" }
    severity_rules = {
      extract = [{ type = "json", path = ["level"] }]
      remap   = [{ pattern = "^warn$", value = "warning", case_insensitive = true }]
    }
  }
}

resource "telescope_source" "pods" {
  slug            = "pods"
  name            = "Pods"
  connection_slug = telescope_connection.kubernetes.slug

  kubernetes = {
    namespace          = "production"
    pod_label_selector = "app=web"
  }
}
