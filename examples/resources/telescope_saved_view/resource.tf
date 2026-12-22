resource "telescope_saved_view" "errors" {
  source      = telescope_source.app.slug
  slug        = "errors"
  scope       = "source"
  name        = "Errors of the last hour"
  description = "Every error of the app, newest first."
  query       = "level='error'"
  columns     = "timestamp, level, message"
  start       = "now-1h"
  end         = "now"
  limit       = 200
}

resource "telescope_saved_view" "mine" {
  source = telescope_source.app.slug
  slug   = "my-slow-requests"
  scope  = "personal"
  shared = true
  name   = "Slow requests"
  query  = "duration_ms > 1000"
  start  = "2026-01-01T00:00:00Z"
  end    = "2026-01-02T00:00:00Z"
}
