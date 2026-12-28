resource "harness_platform_triggers" "example" {
  identifier = "identifier"
  org_id     = "orgIdentifer"
  project_id = "projectIdentifier"
  name       = "name"
  target_id  = "pipelineIdentifier"
  yaml       = <<-EOT
  trigger:
    name: name
    identifier: identifier
    enabled: true
    description: ""
    tags: {}
    projectIdentifier: projectIdentifier
    orgIdentifier: orgIdentifer
    pipelineIdentifier: pipelineIdentifier
    source:
      type: Webhook
      spec:
        type: Github
        spec:
          type: Push
          spec:
            connectorRef: account.TestAccResourceConnectorGithub_Ssh_IZBeG
            autoAbortPreviousExecutions: false
            payloadConditions:
            - key: changedFiles
              operator: Equals
              value: value
            - key: targetBranch
              operator: Equals
              value: value
            headerConditions: []
            repoName: repoName
            actions: []
    inputYaml: |
      pipeline: {}\n
    EOT
}

### Trigger for an org pipeline (leave out org_id too for an account pipeline)
resource "harness_platform_triggers" "org_example" {
  identifier = "identifier"
  name       = "name"
  org_id     = "orgIdentifier"
  target_id  = "pipelineIdentifier"
  yaml       = <<-EOT
    trigger:
      name: name
      identifier: identifier
      enabled: true
      orgIdentifier: orgIdentifier
      pipelineIdentifier: pipelineIdentifier
      source:
        type: Scheduled
        spec:
          type: Cron
          spec:
            expression: 0 2 * * *
  EOT
}
