# Keep the destroy assignment on the workspace. This resource manages its schedule.
resource "harness_platform_workspace" "example" {
  org_id              = "example_org"
  project_id          = "example_project"
  identifier          = "example_workspace"
  name                = "Example workspace"
  provisioner_type    = "terraform"
  provisioner_version = "1.5.6"
  repository          = "example_repo"
  repository_branch   = "main"

  default_pipelines = {
    destroy = "my_destroy_pipeline"
  }
}

resource "harness_platform_iacm_default_pipeline_destroy" "example" {
  org_id           = harness_platform_workspace.example.org_id
  project_id       = harness_platform_workspace.example.project_id
  workspace_id     = harness_platform_workspace.example.id
  provisioner_type = harness_platform_workspace.example.provisioner_type
  pipeline_id      = harness_platform_workspace.example.default_pipelines["destroy"]

  # This schedules destruction in seven days and workspace deletion two days later.
  enable              = true
  destroy_delay_value = 7
  destroy_delay_unit  = "days"
  delete_workspace    = true
  delete_delay_value  = 2
  delete_delay_unit   = "days"

  # For fixed dates replace the two delay pairs above with the following fields.
  # destroy_on_date = "2099-01-15"
  # delete_on_date  = "2099-01-17"
}
