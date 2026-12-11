# Reads outputs another workspace shares with this one. Only works inside a Harness IaCM
# workspace stage, where Harness supplies the shared-outputs bundle.
data "harness_platform_workspace_shared_outputs" "network" {
  org_id       = "platform"
  project_id   = "network"
  identifier   = "core_network"
  output_names = ["vpc_id", "subnet_ids"]
}

locals {
  vpc_id     = data.harness_platform_workspace_shared_outputs.network.outputs.vpc_id
  subnet_ids = data.harness_platform_workspace_shared_outputs.network.outputs.subnet_ids
}

# Sensitive outputs the producer shares with a value appear in `sensitive_outputs`, which
# Terraform treats as sensitive.
data "harness_platform_workspace_shared_outputs" "database" {
  org_id       = "platform"
  project_id   = "data"
  identifier   = "orders_db"
  output_names = ["db_password"]
}

locals {
  db_password = data.harness_platform_workspace_shared_outputs.database.sensitive_outputs.db_password
}
