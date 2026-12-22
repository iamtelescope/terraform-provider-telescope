resource "telescope_user" "alice" {
  username   = "alice"
  first_name = "Alice"
  last_name  = "Smith"

  # Change the value, for example to "2", to reset Alice: the password is
  # wiped, her sessions and API tokens are deleted, and a new invite is made.
  reset_version = "1"
}

output "alice_invite" {
  value     = telescope_user.alice.invite_code
  sensitive = true
}
