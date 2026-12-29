# Project level
data "harness_platform_config_variable_set" "project" {
  identifier = "web_defaults"
  org_id     = "default"
  project_id = "my_project"
}

# Account level. Attach it as "account.${data.harness_platform_config_variable_set.account.id}".
data "harness_platform_config_variable_set" "account" {
  identifier = "shared_ansible_vars"
}
