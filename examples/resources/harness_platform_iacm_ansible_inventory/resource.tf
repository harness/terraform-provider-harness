resource "harness_platform_iacm_ansible_inventory" "manual" {
  identifier = "my_inventory"
  name       = "my-inventory"
  org_id     = harness_platform_organization.example.id
  project_id = harness_platform_project.example.id
  type       = "manual"
  tags       = ["env:prod"]

  groups {
    identifier = "web"
    name       = "web"
    hosts      = ["web-1.example.com", "web-2.example.com"]
    vars {
      key        = "ansible_user"
      value      = "ubuntu"
      value_type = "string"
    }
  }

  # Host-level variables. Group membership stays in groups.hosts.
  hosts {
    address = "web-1.example.com"
    vars {
      key        = "ansible_port"
      value      = "2222"
      value_type = "string"
    }
  }

  # A host listed only here belongs to no group.
  hosts {
    address = "bastion.example.com"
  }

  vars {
    key        = "ansible_port"
    value      = "22"
    value_type = "string"
  }
}

# Hosts, groups and group_vars are read from the repository at run time.
resource "harness_platform_iacm_ansible_inventory" "remote" {
  identifier = "my_remote_inventory"
  name       = "my-remote-inventory"
  org_id     = harness_platform_organization.example.id
  project_id = harness_platform_project.example.id
  type       = "remote"

  remote_source {
    repository           = "ansible-inventories"
    repository_branch    = "main"
    repository_connector = "account.github"
    repository_path      = "inventories/production/hosts.yml"
  }

  vars {
    key        = "env"
    value      = "production"
    value_type = "string"
  }
}
