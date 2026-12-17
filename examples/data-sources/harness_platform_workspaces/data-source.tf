data "harness_platform_workspaces" "all" {
  org_id     = "org_id"
  project_id = "project_id"
}

data "harness_platform_workspaces" "filtered" {
  org_id      = "org_id"
  project_id  = "project_id"
  search_term = "payments"
  tags        = ["team", "env:prod"]
  status      = ["active", "drifted"]
}
