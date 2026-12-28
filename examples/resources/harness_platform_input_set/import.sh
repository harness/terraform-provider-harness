# Import an input set of an account pipeline
terraform import harness_platform_input_set.example <pipeline_id>/<input_set_id>

# Import an input set of an org pipeline
terraform import harness_platform_input_set.example <org_id>/<pipeline_id>/<input_set_id>

# Import an input set of a project pipeline
terraform import harness_platform_input_set.example <org_id>/<project_id>/<pipeline_id>/<input_set_id>
