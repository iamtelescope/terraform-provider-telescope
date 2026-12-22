resource "telescope_role" "reader" {
  kind        = "connection"
  slug        = "reader"
  name        = "Reader"
  description = "Reads the logs of a connection."
  permissions = ["read", "use"]
}
