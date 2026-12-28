data "harness_platform_pipeline" "example" {
  identifier = "identifier"
  org_id     = "org_id"
  project_id = "project_id"
}

# Org pipeline. Leave out org_id too for an account pipeline.
data "harness_platform_pipeline" "org_example" {
  identifier = "identifier"
  org_id     = "org_id"
}
