data "telescope_guardrail_override" "alice" {
  resource_kind = "source"
  resource_name = "app"
  subject_kind  = "user"
  subject_name  = "alice"
}
