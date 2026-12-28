# Import a trigger of an account pipeline
terraform import harness_platform_triggers.example <target_id>/<triggers_id>

# Import a trigger of an org pipeline
terraform import harness_platform_triggers.example <org_id>/<target_id>/<triggers_id>

# Import a trigger of a project pipeline
terraform import harness_platform_triggers.example <org_id>/<project_id>/<target_id>/<triggers_id>
