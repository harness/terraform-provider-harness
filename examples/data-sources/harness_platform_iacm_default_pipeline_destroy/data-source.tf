data "harness_platform_iacm_default_pipeline_destroy" "example" {
  org_id           = "example_org"
  project_id       = "example_project"
  workspace_id     = "example_workspace"
  provisioner_type = "terraform"
}

output "automatic_destruction_enabled" {
  value = data.harness_platform_iacm_default_pipeline_destroy.example.enabled
}

output "destroy_settings_source" {
  value = data.harness_platform_iacm_default_pipeline_destroy.example.source
}
