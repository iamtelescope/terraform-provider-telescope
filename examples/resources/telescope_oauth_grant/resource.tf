# A grant cannot be created: import it, then narrow it.
import {
  to = telescope_oauth_grant.laptop
  id = "telescopectl-laptop"
}

resource "telescope_oauth_grant" "laptop" {
  slug = "telescopectl-laptop"
  name = "telescopectl on my laptop"
  set  = "explore"

  sources = ["app-logs"]
}
