data "telescope_saved_view" "errors" {
  source = "app"
  slug   = "errors"
}

output "errors_query" {
  value = data.telescope_saved_view.errors.query
}
