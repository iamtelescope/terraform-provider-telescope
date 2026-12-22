resource "telescope_service_account" "ci" {
  slug        = "ci"
  description = "Deploys from CI."
}
