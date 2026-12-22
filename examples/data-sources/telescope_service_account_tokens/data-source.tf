data "telescope_service_account_tokens" "ci" {
  service_account = "ci"
}

output "expiring" {
  value = [for t in data.telescope_service_account_tokens.ci.tokens : t.slug if t.expire_time != null]
}
