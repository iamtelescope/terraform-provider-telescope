# A token cannot do more than its owner, so the role comes first.
resource "telescope_role_binding" "ci" {
  resource_kind = "source"
  resource_name = "app-logs"
  subject_kind  = "service_account"
  subject_name  = telescope_service_account.ci.slug
  role          = "tlsc-user"
}

resource "telescope_service_account_token" "ci" {
  service_account = telescope_service_account.ci.slug
  slug            = "deploy"
  name            = "Deploy"

  scopes = [{
    kind        = "source"
    name        = "app-logs"
    permissions = ["read", "use"]
  }]

  depends_on = [telescope_role_binding.ci]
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
