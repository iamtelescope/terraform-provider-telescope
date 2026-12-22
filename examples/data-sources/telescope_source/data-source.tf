data "telescope_source" "app" {
  slug = "app"
}

output "app_columns" {
  value = [for c in data.telescope_source.app.columns : c.name]
}
