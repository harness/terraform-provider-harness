# Both lookup forms require the parent organization.
data "harness_platform_project" "by_id" {
  identifier = "payments"
  org_id     = "engineering"
}

data "harness_platform_project" "by_name" {
  name   = "Payments"
  org_id = "engineering"
}

output "project_modules" {
  value = data.harness_platform_project.by_id.modules
}
