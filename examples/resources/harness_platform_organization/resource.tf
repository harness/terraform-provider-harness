# Set HARNESS_IMPORT_STRATEGY=auto_import_if_exists before applying to
# adopt an existing organization with this identifier in the configured account.
resource "harness_platform_organization" "example" {
  identifier  = "engineering"
  name        = "Engineering"
  description = "Teams responsible for application delivery"
  tags        = ["owner:platform", "cost_center:engineering"]
}
