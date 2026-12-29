resource "harness_platform_config_variable_set" "example" {
  identifier  = "web_defaults"
  name        = "Web defaults"
  description = "Shared variables for the web playbooks"
  org_id      = harness_platform_organization.example.id
  project_id  = harness_platform_project.example.id

  environment_variable {
    key        = "ANSIBLE_HOST_KEY_CHECKING"
    value      = "false"
    value_type = "string"
  }

  ansible_variable {
    key        = "http_port"
    value      = "8080"
    value_type = "number"
  }

  ansible_variable {
    key        = "packages"
    value      = jsonencode(["nginx", "certbot"])
    value_type = "json"
  }

  ansible_variable {
    key        = "db_password"
    value      = "account.db_password"
    value_type = "secret"
  }
}

# Reference the set through its attributes so Terraform detaches it before
# deleting it. The server refuses to delete a set that is still attached.
resource "harness_platform_iacm_ansible_playbook" "example" {
  identifier      = "site"
  name            = "site"
  org_id          = harness_platform_organization.example.id
  project_id      = harness_platform_project.example.id
  repository      = "ansible"
  repository_path = "site.yml"

  variable_sets = [harness_platform_config_variable_set.example.id]
}
