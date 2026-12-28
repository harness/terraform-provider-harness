# Import an account pipeline
terraform import harness_platform_pipeline.example <pipeline_id>

# Import an org pipeline
terraform import harness_platform_pipeline.example <org_id>/<pipeline_id>

# Import a project pipeline from the default branch
terraform import harness_platform_pipeline.example <org_id>/<project_id>/<pipeline_id>

# Import a project pipeline from a non-default branch
terraform import harness_platform_pipeline.example <org_id>/<project_id>/<pipeline_id>/<branch>
