resource "telescope_service_account_token" "ci" {
  service_account = telescope_service_account.ci.slug
  slug            = "deploy"
  name            = "Deploy"

  scopes = [{
    kind        = "source"
    name        = "app-logs"
    permissions = ["read"]
  }]
}

# Rotation: every generation gets a new slug, and the new token exists
# before the old one is deleted.
resource "time_rotating" "ci" {
  rotation_days = 30
}

resource "telescope_service_account_token" "rotated" {
  service_account = telescope_service_account.ci.slug
  slug_prefix     = "deploy"
  name            = "Deploy ${time_rotating.ci.id}"

  lifecycle {
    create_before_destroy = true
  }
}
