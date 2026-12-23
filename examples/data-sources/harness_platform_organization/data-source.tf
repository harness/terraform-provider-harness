# Use either identifier or name for a read-only lookup.
data "harness_platform_organization" "by_id" {
  identifier = "engineering"
}

data "harness_platform_organization" "by_name" {
  name = "Engineering"
}

output "organization_tags" {
  value = data.harness_platform_organization.by_id.tags
}
