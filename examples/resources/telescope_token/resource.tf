# A personal token of the person whose token the provider uses.
resource "telescope_token" "laptop" {
  slug        = "laptop"
  name        = "Laptop"
  expire_time = "2027-01-01T00:00:00Z"
}
