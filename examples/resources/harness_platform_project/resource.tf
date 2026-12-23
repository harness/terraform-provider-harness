# Use the existing parent organization without taking ownership of it.
data "harness_platform_organization" "parent" {
  identifier = "engineering"
}

# HARNESS_IMPORT_STRATEGY=auto_import_if_exists matches the project by
# both org_id and identifier. An omitted color keeps the existing value.
resource "harness_platform_project" "example" {
  identifier  = "payments"
  org_id      = data.harness_platform_organization.parent.id
  name        = "Payments"
  description = "Payment service delivery pipelines"
  color       = "#0063F7"
  tags        = ["owner:payments", "environment:production"]
}
