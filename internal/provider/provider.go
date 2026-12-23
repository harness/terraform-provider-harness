package provider

import (
	"context"
	"fmt"
	"github.com/harness/terraform-provider-harness/internal/service/pipeline/policy"
	"github.com/harness/terraform-provider-harness/internal/service/pipeline/policyset"
	"log"
	"net/url"
	"strings"

	"github.com/harness/terraform-provider-harness/internal/service/platform/module_registry_testing"
	"github.com/harness/terraform-provider-harness/internal/service/platform/provider_registry"

	"github.com/harness/terraform-provider-harness/internal/service/platform/default_notification_template_set"

	"github.com/harness/terraform-provider-harness/internal/service/platform/central_notification_channel"
	"github.com/harness/terraform-provider-harness/internal/service/platform/central_notification_rule"

	"github.com/harness/harness-go-sdk/harness/har"
	"github.com/harness/harness-go-sdk/harness/idp"
	"github.com/harness/harness-go-sdk/harness/ldap"
	"github.com/harness/harness-go-sdk/harness/po"
	"github.com/harness/harness-go-sdk/harness/split"
	"github.com/harness/harness-go-sdk/harness/svcdiscovery"

	"github.com/harness/harness-go-sdk/harness/chaos"
	sdkloadtest "github.com/harness/harness-go-sdk/harness/loadtest"
	cdng_service "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/service"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/action_template"
	chaos_hub "github.com/harness/terraform-provider-harness/internal/service/chaos/chaos_hub"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/chaos_hub_v2"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/experiment"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/experiment_template"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/fault_template"
	image_registry "github.com/harness/terraform-provider-harness/internal/service/chaos/image_registry"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/infrastructure"
	chaos_infrastructure_v2 "github.com/harness/terraform-provider-harness/internal/service/chaos/infrastructure_v2"
	chaos_loadtest "github.com/harness/terraform-provider-harness/internal/service/chaos/loadtest"
	chaos_onboarding "github.com/harness/terraform-provider-harness/internal/service/chaos/onboarding"
	"github.com/harness/terraform-provider-harness/internal/service/chaos/probe_template"
	chaos_scan "github.com/harness/terraform-provider-harness/internal/service/chaos/scan"
	chaos_security_governance "github.com/harness/terraform-provider-harness/internal/service/chaos/security_governance"
	chaos_security_governance_v3 "github.com/harness/terraform-provider-harness/internal/service/chaos/security_governance_v3"
	har_lifecycle "github.com/harness/terraform-provider-harness/internal/service/har/lifecycle"
	har_registry "github.com/harness/terraform-provider-harness/internal/service/har/registry"
	pipeline_gitx "github.com/harness/terraform-provider-harness/internal/service/pipeline/gitx/webhook"
	"github.com/harness/terraform-provider-harness/internal/service/platform/cdb/dashboards"
	"github.com/harness/terraform-provider-harness/internal/service/platform/cdb/folders"
	"github.com/harness/terraform-provider-harness/internal/service/platform/cluster_orchestrator"
	dbinstance "github.com/harness/terraform-provider-harness/internal/service/platform/db_instance"
	dbschema "github.com/harness/terraform-provider-harness/internal/service/platform/db_schema"
	pl_delegates "github.com/harness/terraform-provider-harness/internal/service/platform/delegates"
	governance_enforcement "github.com/harness/terraform-provider-harness/internal/service/platform/governance/enforcement"
	governance_rule "github.com/harness/terraform-provider-harness/internal/service/platform/governance/rule"
	governance_rule_set "github.com/harness/terraform-provider-harness/internal/service/platform/governance/rule_set"
	"github.com/harness/terraform-provider-harness/internal/service/platform/module_registry"
	"github.com/harness/terraform-provider-harness/internal/service/platform/notification_rule"
	"github.com/harness/terraform-provider-harness/internal/service/platform/service_account"
	"github.com/harness/terraform-provider-harness/internal/service/platform/variable_set"
	service_discovery_agent "github.com/harness/terraform-provider-harness/internal/service/service_discovery/agent"
	service_discovery_setting "github.com/harness/terraform-provider-harness/internal/service/service_discovery/setting"
	split_svc "github.com/harness/terraform-provider-harness/internal/service/split"

	cdng_manual_freeze "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/manual_freeze"
	"github.com/harness/terraform-provider-harness/internal/service/platform/ansible_inventory"
	"github.com/harness/terraform-provider-harness/internal/service/platform/ansible_playbook"
	"github.com/harness/terraform-provider-harness/internal/service/platform/authentication_settings"
	"github.com/harness/terraform-provider-harness/internal/service/platform/feature_flag"
	"github.com/harness/terraform-provider-harness/internal/service/platform/feature_flag_target"
	feature_flag_target_group "github.com/harness/terraform-provider-harness/internal/service/platform/feature_flag_target_group"
	"github.com/harness/terraform-provider-harness/internal/service/platform/ff_api_key"
	"github.com/harness/terraform-provider-harness/internal/service/platform/gitops/agent_yaml"
	gitops_filters "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/filters"
	"github.com/harness/terraform-provider-harness/internal/service/platform/iacm"
	"github.com/harness/terraform-provider-harness/internal/service/platform/ip_allowlist"
	"github.com/harness/terraform-provider-harness/internal/service/platform/repo_rule_branch"
	"github.com/harness/terraform-provider-harness/internal/service/platform/repo_webhook"
	"github.com/harness/terraform-provider-harness/internal/service/platform/setting"
	pl_user "github.com/harness/terraform-provider-harness/internal/service/platform/user"
	"github.com/harness/terraform-provider-harness/internal/service/platform/usergroup"
	"github.com/harness/terraform-provider-harness/internal/service/platform/workspace"
	"github.com/sirupsen/logrus"

	"github.com/harness/harness-go-sdk/harness"
	"github.com/harness/harness-go-sdk/harness/cd"
	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/harness/harness-go-sdk/harness/dbops"
	"github.com/harness/harness-go-sdk/harness/helpers"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/harness-go-sdk/harness/utils"
	openapi_client_nextgen "github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/service/cd/account"
	"github.com/harness/terraform-provider-harness/internal/service/cd/application"
	"github.com/harness/terraform-provider-harness/internal/service/cd/cloudprovider"
	cd_connector "github.com/harness/terraform-provider-harness/internal/service/cd/connector"
	"github.com/harness/terraform-provider-harness/internal/service/cd/delegate"
	"github.com/harness/terraform-provider-harness/internal/service/cd/environment"
	"github.com/harness/terraform-provider-harness/internal/service/cd/secrets"
	"github.com/harness/terraform-provider-harness/internal/service/cd/service"
	"github.com/harness/terraform-provider-harness/internal/service/cd/sso"
	cd_trigger "github.com/harness/terraform-provider-harness/internal/service/cd/trigger"
	"github.com/harness/terraform-provider-harness/internal/service/cd/user"
	"github.com/harness/terraform-provider-harness/internal/service/cd/yamlconfig"
	cdng_connector_artifactRepositories "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/connector/artifactRepositories"
	cdng_connector_cloudProviders "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/connector/cloudProviders"
	cdng_connector_codeRepositories "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/connector/codeRepositories"
	cdng_environment "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/environment"
	cdng_environment_group "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/environment_group"
	cdng_environment_service_overrides "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/environment_service_overrides"
	cdng_file_store "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/file_store"
	cdng_filters "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/filters"
	cdng_infrastructure "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/infrastructure"
	pl_account "github.com/harness/terraform-provider-harness/internal/service/platform/account"
	pl_apikey "github.com/harness/terraform-provider-harness/internal/service/platform/api_key"
	as_alert "github.com/harness/terraform-provider-harness/internal/service/platform/autostopping/alert"
	"github.com/harness/terraform-provider-harness/internal/service/platform/autostopping/load_balancer"
	as_rule "github.com/harness/terraform-provider-harness/internal/service/platform/autostopping/rule"
	"github.com/harness/terraform-provider-harness/internal/service/platform/autostopping/schedule"
	"github.com/harness/terraform-provider-harness/internal/service/platform/ccm_filters"
	"github.com/harness/terraform-provider-harness/internal/service/platform/connector"
	pl_secretManagers "github.com/harness/terraform-provider-harness/internal/service/platform/connector/secretManagers"
	pl_current_user "github.com/harness/terraform-provider-harness/internal/service/platform/current_user"
	pl_delegatetoken "github.com/harness/terraform-provider-harness/internal/service/platform/delegate_token"
	pl_environment_clusters_mapping "github.com/harness/terraform-provider-harness/internal/service/platform/environment_clusters_mapping"
	gitops_agent "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/agent"
	gitops_project_mapping "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/app_project"
	gitops_applications "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/applications"
	gitops_applicationsets "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/applicationset"
	gitops_cluster "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/cluster"
	gitops_gnupg "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/gnupg"
	gitops_project "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/project"
	gitops_repository "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/repository"
	gitops_repo_cert "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/repository_certificates"
	gitops_repo_cred "github.com/harness/terraform-provider-harness/internal/service/platform/gitops/repository_credentials"

	cdng_overrides "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/overrides"
	cdng_service_overrides_v2 "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/service_overrides_v2"
	cdng_variables "github.com/harness/terraform-provider-harness/internal/service/cd_nextgen/variables"
	pipeline_input_set "github.com/harness/terraform-provider-harness/internal/service/pipeline/input_set"
	"github.com/harness/terraform-provider-harness/internal/service/pipeline/pipeline"
	"github.com/harness/terraform-provider-harness/internal/service/pipeline/pipeline_filters"
	pipeline_template "github.com/harness/terraform-provider-harness/internal/service/pipeline/template"
	pipeline_template_filters "github.com/harness/terraform-provider-harness/internal/service/pipeline/template_filters"
	"github.com/harness/terraform-provider-harness/internal/service/pipeline/trigger_pipeline"
	pipeline_triggers "github.com/harness/terraform-provider-harness/internal/service/pipeline/triggers"
	"github.com/harness/terraform-provider-harness/internal/service/platform/default_images"
	idp_resource "github.com/harness/terraform-provider-harness/internal/service/platform/idp"
	"github.com/harness/terraform-provider-harness/internal/service/platform/monitored_service"
	"github.com/harness/terraform-provider-harness/internal/service/platform/organization"
	pl_permissions "github.com/harness/terraform-provider-harness/internal/service/platform/permissions"
	"github.com/harness/terraform-provider-harness/internal/service/platform/project"
	pl_provider "github.com/harness/terraform-provider-harness/internal/service/platform/provider"
	"github.com/harness/terraform-provider-harness/internal/service/platform/repo"
	"github.com/harness/terraform-provider-harness/internal/service/platform/resource_group"
	"github.com/harness/terraform-provider-harness/internal/service/platform/role_assignments"
	"github.com/harness/terraform-provider-harness/internal/service/platform/roles"
	"github.com/harness/terraform-provider-harness/internal/service/platform/secret"
	"github.com/harness/terraform-provider-harness/internal/service/platform/slo"
	time_sleep "github.com/harness/terraform-provider-harness/internal/service/platform/time_sleep"
	pl_token "github.com/harness/terraform-provider-harness/internal/service/platform/token"

	"github.com/harness/harness-go-sdk/logging"
	openapi_client_logging "github.com/harness/harness-openapi-go-client/logging"
	"github.com/hashicorp/go-cleanhttp"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func init() {
	// Set descriptions to support markdown syntax, this will be used in document generation
	// and the language server.
	schema.DescriptionKind = schema.StringMarkdown

	// Customize the content of descriptions when output. For example you can add defaults on
	// to the exported descriptions if present.
	// schema.SchemaDescriptionBuilder = func(s *schema.Schema) string {
	// 	desc := s.Description
	// 	if s.Default != nil {
	// 		desc += fmt.Sprintf(" Defaults to `%v`.", s.Default)
	// 	}
	// 	return strings.TrimSpace(desc)
	// }
}

func Provider(version string) func() *schema.Provider {
	return func() *schema.Provider {
		p := &schema.Provider{
			Schema: map[string]*schema.Schema{
				"endpoint": {
					Description: fmt.Sprintf("The URL of the Harness API endpoint. The default is `https://app.harness.io/gateway`. This can also be set using the `%s` environment variable.", helpers.EnvVars.Endpoint.String()),
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(helpers.EnvVars.Endpoint.String(), utils.BaseUrl),
				},
				"fme_admin_api_endpoint": {
					Description: "The URL of the Harness FME admin API endpoint. When unset, it is derived from the Harness API endpoint. This can also be set using the `FME_ADMIN_API_ENDPOINT` environment variable.",
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc("FME_ADMIN_API_ENDPOINT", nil),
				},
				"account_id": {
					Description: fmt.Sprintf("The Harness account id. This can also be set using the `%s` environment variable.", helpers.EnvVars.AccountId.String()),
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(helpers.EnvVars.AccountId.String(), nil),
				},
				"api_key": {
					Description: fmt.Sprintf("The Harness API key. This can also be set using the `%s` environment variable. For more information to create an API key in FirstGen, see https://docs.harness.io/article/smloyragsm-api-keys#create_an_api_key.", helpers.EnvVars.ApiKey.String()),
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(helpers.EnvVars.ApiKey.String(), nil),
				},
				"platform_api_key": {
					Description: fmt.Sprintf("The API key for the Harness next gen platform. This can also be set using the `%s` environment variable. For more information to create an API key in NextGen, see https://docs.harness.io/article/tdoad7xrh9-add-and-manage-api-keys.", helpers.EnvVars.PlatformApiKey.String()),
					Type:        schema.TypeString,
					Optional:    true,
					DefaultFunc: schema.EnvDefaultFunc(helpers.EnvVars.PlatformApiKey.String(), nil),
				},
				"import_strategy": {
					Description: "Controls automatic import for organizations and projects. Defaults to disabled. " +
						"Use auto_import_if_exists to adopt and reconcile during apply, or diff_if_exists to stop with a comparison when found. " +
						"This can also be set using the HARNESS_IMPORT_STRATEGY environment variable.",
					Type:         schema.TypeString,
					Optional:     true,
					DefaultFunc:  schema.EnvDefaultFunc("HARNESS_IMPORT_STRATEGY", ""),
					ValidateFunc: validateImportStrategy,
				},
			},
			DataSourcesMap: map[string]*schema.Resource{
				"harness_platform_template":                           pipeline_template.DataSourceTemplate(),
				"harness_platform_connector_azure_key_vault":          pl_secretManagers.DataSourceConnectorAzureKeyVault(),
				"harness_platform_connector_gcp_cloud_cost":           connector.DataSourceConnectorGCPCloudCost(),
				"harness_platform_connector_kubernetes_cloud_cost":    connector.DatasourceConnectorKubernetesCloudCost(),
				"harness_platform_connector_azure_cloud_cost":         connector.DataSourceConnectorAzureCloudCost(),
				"harness_platform_connector_appdynamics":              connector.DatasourceConnectorAppDynamics(),
				"harness_platform_connector_elasticsearch":            connector.DatasourceConnectorElasticSearch(),
				"harness_platform_connector_artifactory":              cdng_connector_artifactRepositories.DatasourceConnectorArtifactory(),
				"harness_platform_connector_aws_secret_manager":       pl_secretManagers.DatasourceConnectorAwsSM(),
				"harness_platform_connector_aws":                      cdng_connector_cloudProviders.DatasourceConnectorAws(),
				"harness_platform_connector_anthropic_model":          connector.DatasourceConnectorAnthropicModel(),
				"harness_platform_connector_awscc":                    connector.DatasourceConnectorAwsCC(),
				"harness_platform_connector_awskms":                   pl_secretManagers.DatasourceConnectorAwsKms(),
				"harness_platform_connector_azure_repo":               cdng_connector_codeRepositories.DatasourceConnectorAzureRepo(),
				"harness_platform_connector_bitbucket":                cdng_connector_codeRepositories.DatasourceConnectorBitbucket(),
				"harness_platform_connector_customhealthsource":       connector.DatasourceConnectorCustomHealthSource(),
				"harness_platform_connector_datadog":                  connector.DatasourceConnectorDatadog(),
				"harness_platform_connector_docker":                   cdng_connector_artifactRepositories.DatasourceConnectorDocker(),
				"harness_platform_connector_jdbc":                     connector.DatasourceConnectorJDBC(),
				"harness_platform_connector_dynatrace":                connector.DatasourceConnectorDynatrace(),
				"harness_platform_connector_gcp":                      cdng_connector_cloudProviders.DatasourceConnectorGcp(),
				"harness_platform_connector_gcp_kms":                  pl_secretManagers.DatasourceConnectorGcpKms(),
				"harness_platform_connector_gcp_secret_manager":       pl_secretManagers.DatasourceConnectorGcpSM(),
				"harness_platform_gcp_projects":                       connector.DataSourceGcpProjects(),
				"harness_platform_connector_git":                      cdng_connector_codeRepositories.DatasourceConnectorGit(),
				"harness_platform_connector_github":                   cdng_connector_codeRepositories.DatasourceConnectorGithub(),
				"harness_platform_connector_gitlab":                   cdng_connector_codeRepositories.DatasourceConnectorGitlab(),
				"harness_platform_connector_helm":                     cdng_connector_artifactRepositories.DatasourceConnectorHelm(),
				"harness_platform_connector_oci_helm":                 cdng_connector_artifactRepositories.DatasourceConnectorOciHelm(),
				"harness_platform_connector_jira":                     connector.DatasourceConnectorJira(),
				"harness_platform_connector_jenkins":                  cdng_connector_artifactRepositories.DataSourceConnectorJenkins(),
				"harness_platform_connector_kubernetes":               cdng_connector_cloudProviders.DatasourceConnectorKubernetes(),
				"harness_platform_connector_nexus":                    cdng_connector_artifactRepositories.DatasourceConnectorNexus(),
				"harness_platform_connector_openai_model":             connector.DatasourceConnectorOpenAIModel(),
				"harness_platform_connector_pagerduty":                connector.DatasourceConnectorPagerDuty(),
				"harness_platform_connector_prometheus":               connector.DatasourceConnectorPrometheus(),
				"harness_platform_connector_rancher":                  cdng_connector_cloudProviders.DatasourceConnectorRancher(),
				"harness_platform_connector_splunk":                   connector.DatasourceConnectorSplunk(),
				"harness_platform_connector_spot":                     cdng_connector_cloudProviders.DatasourceConnectorSpot(),
				"harness_platform_connector_terraform_cloud":          cdng_connector_cloudProviders.DatasourceConnectorTerraformCloud(),
				"harness_platform_connector_sumologic":                connector.DatasourceConnectorSumologic(),
				"harness_platform_connector_pdc":                      cdng_connector_cloudProviders.DatasourceConnectorPdc(),
				"harness_platform_connector_custom_secret_manager":    pl_secretManagers.DatasourceConnectorCustomSM(),
				"harness_platform_current_account":                    pl_account.DataSourceCurrentAccount(),
				"harness_platform_current_user":                       pl_current_user.DataSourceCurrentUser(),
				"harness_platform_user":                               pl_user.DataSourceUser(),
				"harness_platform_environment":                        cdng_environment.DataSourceEnvironment(),
				"harness_platform_dashboard_folder":                   folders.DataSourceDashboardFolder(),
				"harness_platform_dashboard_folders":                  folders.DataSourceDashboardFolders(),
				"harness_platform_dashboards":                         dashboards.DataSourceDashboard(),
				"harness_platform_db_schema":                          dbschema.DataSourceDBSchema(),
				"harness_platform_db_instance":                        dbinstance.DataSourceDBInstance(),
				"harness_platform_default_notification_template_set":  default_notification_template_set.DataDefaultNotificationTemplateSet(),
				"harness_platform_environment_list":                   cdng_environment.DataSourceEnvironmentList(),
				"harness_platform_environment_group":                  cdng_environment_group.DataSourceEnvironmentGroup(),
				"harness_platform_environment_clusters_mapping":       pl_environment_clusters_mapping.DataSourceEnvironmentClustersMapping(),
				"harness_platform_environment_service_overrides":      cdng_environment_service_overrides.DataSourceEnvironmentServiceOverrides(),
				"harness_platform_service_overrides_v2":               cdng_service_overrides_v2.DataSourceServiceOverrides(),
				"harness_platform_provider":                           pl_provider.DataSourceProvider(),
				"harness_platform_overrides":                          cdng_overrides.DataSourceOverrides(),
				"harness_platform_gitops_agent":                       gitops_agent.DataSourceGitopsAgent(),
				"harness_platform_gitops_agent_deploy_yaml":           agent_yaml.DataSourceGitopsAgentDeployYaml(),
				"harness_platform_gitops_agent_operator_yaml":         agent_yaml.DataSourceGitopsAgentOperatorYaml(),
				"harness_platform_gitops_applications":                gitops_applications.DataSourceGitopsApplications(),
				"harness_platform_gitops_cluster":                     gitops_cluster.DataSourceGitopsCluster(),
				"harness_platform_gitops_gnupg":                       gitops_gnupg.DataSourceGitopsGnupg(),
				"harness_platform_gitops_app_project_mapping":         gitops_project_mapping.DatasourceGitopsAppProjectMapping(),
				"harness_platform_gitops_repository":                  gitops_repository.DataSourceGitopsRepository(),
				"harness_platform_gitops_repo_cert":                   gitops_repo_cert.DataSourceGitOpsRepoCert(),
				"harness_platform_gitops_repo_cred":                   gitops_repo_cred.DataSourceGitOpsRepoCred(),
				"harness_platform_infrastructure":                     cdng_infrastructure.DataSourceInfrastructure(),
				"harness_platform_input_set":                          pipeline_input_set.DataSourceInputSet(),
				"harness_platform_monitored_service":                  monitored_service.DataSourceMonitoredService(),
				"harness_platform_organization":                       organization.DataSourceOrganization(),
				"harness_platform_pipeline":                           pipeline.DataSourcePipeline(),
				"harness_platform_pipeline_list":                      pipeline.DataSourcePipelineList(),
				"harness_platform_permissions":                        pl_permissions.DataSourcePermissions(),
				"harness_platform_project":                            project.DataSourceProject(),
				"harness_platform_project_list":                       project.DataSourceProjectList(),
				"harness_platform_service":                            cdng_service.DataSourceService(),
				"harness_platform_service_list":                       cdng_service.DataSourceServiceList(),
				"harness_platform_usergroup":                          usergroup.DataSourceUserGroup(),
				"harness_platform_secret_text":                        secret.DataSourceSecretText(),
				"harness_platform_secret_file":                        secret.DataSourceSecretFile(),
				"harness_platform_secret_sshkey":                      secret.DataSourceSecretSSHKey(),
				"harness_platform_secret_winrm":                       secret.DataSourceSecretWinRM(),
				"harness_platform_roles":                              roles.DataSourceRoles(),
				"harness_platform_resource_group":                     resource_group.DataSourceResourceGroup(),
				"harness_platform_authentication_settings":            authentication_settings.DataSourceAuthenticationSettings(),
				"harness_platform_service_account":                    service_account.DataSourceServiceAccount(),
				"harness_platform_login_settings":                     authentication_settings.DataSourceLoginSettings(),
				"harness_platform_sso_oauth":                          authentication_settings.DataSourceSSOOAuth(),
				"harness_platform_sso_saml":                           authentication_settings.DataSourceSSOSAML(),
				"harness_platform_sso_ldap":                           authentication_settings.DataSourceSSOLDAP(),
				"harness_platform_triggers":                           pipeline_triggers.DataSourceTriggers(),
				"harness_platform_role_assignments":                   role_assignments.DataSourceRoleAssignments(),
				"harness_platform_variables":                          cdng_variables.DataSourceVariables(),
				"harness_platform_connector_vault":                    pl_secretManagers.DataSourceConnectorVault(),
				"harness_platform_filters":                            cdng_filters.DataSourceFilters(),
				"harness_platform_pipeline_filters":                   pipeline_filters.DataSourcePipelineFilters(),
				"harness_platform_ccm_filters":                        ccm_filters.DataSourceCCMFilters(),
				"harness_platform_template_filters":                   pipeline_template_filters.DataSourceTemplateFilters(),
				"harness_platform_gitops_filters":                     gitops_filters.DataSourceGitOpsFilters(),
				"harness_application":                                 application.DataSourceApplication(),
				"harness_current_account":                             account.DataSourceCurrentAccountConnector(),
				"harness_delegate":                                    delegate.DataSourceDelegate(),
				"harness_delegate_ids":                                delegate.DataSourceDelegateIds(),
				"harness_platform_delegate_list":                      pl_delegates.DataSourceDelegateList(),
				"harness_platform_delegate_default_version":           pl_delegates.DataSourceDelegateDefaultVersion(),
				"harness_encrypted_text":                              secrets.DataSourceEncryptedText(),
				"harness_environment":                                 environment.DataSourceEnvironment(),
				"harness_git_connector":                               cd_connector.DataSourceGitConnector(),
				"harness_secret_manager":                              secrets.DataSourceSecretManager(),
				"harness_service":                                     service.DataSourceService(),
				"harness_platform_slo":                                slo.DataSourceSloService(),
				"harness_platform_notification_rule":                  notification_rule.DataSourceNotificationRuleService(),
				"harness_platform_central_notification_channel":       central_notification_channel.DataSourceCentralNotificationChannelService(),
				"harness_platform_central_notification_rule":          central_notification_rule.DataSourceCentralNotificationRuleService(),
				"harness_platform_pipeline_central_notification_rule": central_notification_rule.DataSourcePipelineCentralNotificationRuleService(),
				"harness_ssh_credential":                              secrets.DataSourceSshCredential(),
				"harness_sso_provider":                                sso.DataSourceSSOProvider(),
				"harness_user_group":                                  user.DataSourceUserGroup(),
				"harness_user":                                        user.DataSourceUser(),
				"harness_yaml_config":                                 yamlconfig.DataSourceYamlConfig(),
				"harness_platform_connector_azure_cloud_provider":     cdng_connector_cloudProviders.DataSourceConnectorAzureCloudProvider(),
				"harness_platform_connector_tas":                      cdng_connector_cloudProviders.DataSourceConnectorTas(),
				"harness_trigger":                                     cd_trigger.DataSourceTrigger(),
				"harness_platform_policy":                             policy.DataSourcePolicy(),
				"harness_platform_policyset":                          policyset.DataSourcePolicyset(),
				"harness_platform_manual_freeze":                      cdng_manual_freeze.DataSourceManualFreeze(),
				"harness_platform_connector_service_now":              connector.DataSourceConnectorSerivceNow(),
				"harness_platform_apikey":                             pl_apikey.DataSourceApiKey(),
				"harness_platform_token":                              pl_token.DataSourceToken(),
				"harness_autostopping_rules":                          as_rule.DataSourceRules(),
				"harness_autostopping_rule_vm":                        as_rule.DataSourceVMRule(),
				"harness_autostopping_rule_scale_group":               as_rule.DataSourceScaleGroupRule(),
				"harness_autostopping_rule_rds":                       as_rule.DataSourceRDSRule(),
				"harness_autostopping_rule_ecs":                       as_rule.DataSourceECSRule(),
				"harness_autostopping_rule_k8s":                       as_rule.DataSourceK8sRule(),
				"harness_platform_file_store_file":                    cdng_file_store.DataSourceFileStoreNodeFile(),
				"harness_platform_file_store_folder":                  cdng_file_store.DataSourceFileStoreNodeFolder(),
				"harness_autostopping_azure_proxy":                    load_balancer.DataSourceAzureProxy(),
				"harness_autostopping_aws_proxy":                      load_balancer.DataSourceAWSProxy(),
				"harness_autostopping_gcp_proxy":                      load_balancer.DataSourceGCPProxy(),
				"harness_autostopping_aws_alb":                        load_balancer.DataSourceAwsALB(),
				"harness_autostopping_azure_gateway":                  load_balancer.DataSourceAzureGateway(),
				"harness_autostopping_schedule":                       schedule.DataSourceFixedSchedule(),
				"harness_autostopping_alert":                          as_alert.DataSourceAlert(),
				"harness_platform_delegatetoken":                      pl_delegatetoken.DataSourceDelegateToken(),
				"harness_platform_workspace":                          workspace.DataSourceWorkspace(),
				"harness_platform_workspace_output":                   workspace.DataSourceWorkspaceOutput(),
				"harness_platform_workspaces":                         workspace.DataSourceWorkspaces(),
				"harness_platform_iacm_default_pipeline":              iacm.DataSourceIacmDefaultPipeline(),
				"harness_platform_iacm_default_pipeline_destroy":      iacm.DataSourceIacmDefaultPipelineDestroy(),
				"harness_platform_iacm_workspace_drift_config":        iacm.DataSourceIacmWorkspaceDriftConfig(),
				"harness_platform_iacm_ansible_inventory":             ansible_inventory.DataSourceAnsibleInventory(),
				"harness_platform_iacm_ansible_playbook":              ansible_playbook.DataSourceAnsiblePlaybook(),
				"harness_platform_repo":                               repo.DataSourceRepo(),
				"harness_platform_repo_rule_branch":                   repo_rule_branch.DataSourceRepoBranchRule(),
				"harness_platform_repo_webhook":                       repo_webhook.DataSourceRepoWebhook(),
				"harness_platform_gitops_app_project":                 gitops_project.DataSourceGitOpsProject(),
				"harness_platform_gitx_webhook":                       pipeline_gitx.DataSourceWebhook(),
				"harness_governance_rule_enforcement":                 governance_enforcement.DatasourceRuleEnforcement(),
				"harness_governance_rule":                             governance_rule.DatasourceRule(),
				"harness_governance_rule_set":                         governance_rule_set.DatasourceRuleSet(),
				"harness_cluster_orchestrator":                        cluster_orchestrator.DataSourceClusterOrchestrator(),
				"harness_cluster_orchestrator_config":                 cluster_orchestrator.DataSourceClusterOrchestratorConfig(),
				"harness_platform_infra_module":                       module_registry.DataSourceInfraModule(),
				"harness_platform_infra_modules":                      module_registry.DataSourceInfraModules(),
				"harness_platform_infra_module_testing":               module_registry_testing.DataSourceInfraModuleTesting(),
				"harness_platform_infra_provider":                     provider_registry.DataSourceInfraProvider(),
				"harness_platform_infra_providers":                    provider_registry.DataSourceInfraProviders(),
				"harness_platform_infra_provider_version":             provider_registry.DataSourceInfraProviderVersion(),
				"harness_platform_infra_provider_versions":            provider_registry.DataSourceInfraProviderVersions(),
				"harness_platform_infra_provider_signing_key":         provider_registry.DataSourceInfraProviderSigningKey(),
				"harness_platform_infra_provider_signing_keys":        provider_registry.DataSourceInfraProviderSigningKeys(),
				"harness_chaos_infrastructure":                        infrastructure.DataSourceChaosInfrastructureService(),
				"harness_chaos_infrastructure_v2":                     chaos_infrastructure_v2.DataSourceChaosInfrastructureV2(),
				"harness_chaos_image_registry":                        image_registry.DataSourceChaosImageRegistry(),
				"harness_chaos_hub":                                   chaos_hub.DataSourceChaosHub(),
				"harness_chaos_hub_v2":                                chaos_hub_v2.DataSourceChaosHubV2(),
				"harness_chaos_action_template":                       action_template.DataSourceActionTemplate(),
				"harness_chaos_probe_template":                        probe_template.DataSourceProbeTemplate(),
				"harness_chaos_fault_template":                        fault_template.DataSourceFaultTemplate(),
				"harness_chaos_experiment_template":                   experiment_template.DataSourceExperimentTemplate(),
				"harness_chaos_experiment":                            experiment.DataSourceChaosExperiment(),
				"harness_chaos_pipeline_scan":                         chaos_scan.DataSourceChaosPipelineScan(),
				"harness_chaos_infrastructure_scan":                   chaos_scan.DataSourceChaosInfrastructureScan(),
				"harness_chaos_load_test":                             chaos_loadtest.DataSourceChaosLoadTest(),
				"harness_chaos_composite_load_test":                   chaos_loadtest.DataSourceChaosCompositeLoadTest(),
				"harness_chaos_load_test_template":                    chaos_loadtest.DataSourceChaosLoadTestTemplate(),
				"harness_chaos_load_test_template_revision":           chaos_loadtest.DataSourceChaosLoadTestTemplateRevision(),
				"harness_chaos_security_governance_condition":         chaos_security_governance.DataSourceChaosSecurityGovernanceCondition(),
				"harness_chaos_security_governance_rule":              chaos_security_governance.DataSourceChaosSecurityGovernanceRule(),
				"harness_chaos_security_governance_condition_v3":      chaos_security_governance_v3.DataSourceChaosSecurityGovernanceConditionV3(),
				"harness_chaos_security_governance_rule_v3":           chaos_security_governance_v3.DataSourceChaosSecurityGovernanceRuleV3(),
				"harness_service_discovery_agent":                     service_discovery_agent.DataSourceServiceDiscoveryAgent(),
				"harness_service_discovery_setting":                   service_discovery_setting.DataSourceSetting(),
				"harness_platform_har_registry":                       har_registry.DataSourceRegistry(),
				"harness_platform_infra_variable_set":                 variable_set.DataSourceVariableSet(),
				"harness_platform_idp_catalog_entity":                 idp_resource.DataSourceCatalogEntity(),
				"harness_platform_idp_environment_blueprint":          idp_resource.DataSourceEnvironmentBlueprint(),
				"harness_platform_idp_environment":                    idp_resource.DataSourceEnvironment(),
				"harness_platform_idp_plugin":                         idp_resource.DataSourcePlugin(),
				"harness_platform_idp_scorecard":                      idp_resource.DataSourceScorecard(),
				"harness_platform_idp_scorecard_check":                idp_resource.DataSourceScorecardCheck(),
				"harness_platform_idp_integration":                    idp_resource.DataSourceIntegration(),
				"harness_platform_idp_integration_kind_mapping":       idp_resource.DataSourceIntegrationKindMapping(),
				"harness_platform_default_images":                     default_images.DataSourceDefaultImages(),
				"harness_fme_environment":                             split_svc.DataSourceFMEEnvironment(),
				"harness_fme_flag_set":                                split_svc.DataSourceFMEFlagSet(),
				"harness_fme_large_segment":                           split_svc.DataSourceFMELargeSegment(),
				"harness_fme_traffic_type":                            split_svc.DataSourceFMETrafficType(),
				"harness_fme_workspace":                               split_svc.DataSourceFMEWorkspace(),
			},
			ResourcesMap: map[string]*schema.Resource{
				"harness_fme_api_key":                                    split_svc.ResourceFMEApiKey(),
				"harness_fme_environment":                                split_svc.ResourceFMEEnvironment(),
				"harness_fme_environment_segment_keys":                   split_svc.ResourceFMEEnvironmentSegmentKeys(),
				"harness_fme_feature_flag":                               split_svc.ResourceFMEFeatureFlag(),
				"harness_fme_feature_flag_definition":                    split_svc.ResourceFMEFeatureFlagDefinition(),
				"harness_fme_flag_set":                                   split_svc.ResourceFMEFlagSet(),
				"harness_fme_large_segment":                              split_svc.ResourceFMELargeSegment(),
				"harness_fme_large_segment_environment_association":      split_svc.ResourceFMELargeSegmentEnvironmentAssociation(),
				"harness_fme_rule_based_segment":                         split_svc.ResourceFMERuleBasedSegment(),
				"harness_fme_rule_based_segment_environment_association": split_svc.ResourceFMERuleBasedSegmentEnvironmentAssociation(),
				"harness_fme_segment":                                    split_svc.ResourceFMESegment(),
				"harness_fme_segment_environment_association":            split_svc.ResourceFMESegmentEnvironmentAssociation(),
				"harness_fme_traffic_type":                               split_svc.ResourceFMETrafficType(),
				"harness_fme_traffic_type_attribute":                     split_svc.ResourceFMETrafficTypeAttribute(),
				"harness_platform_template":                              pipeline_template.ResourceTemplate(),
				"harness_platform_connector_azure_key_vault":             pl_secretManagers.ResourceConnectorAzureKeyVault(),
				"harness_platform_connector_gcp_cloud_cost":              connector.ResourceConnectorGCPCloudCost(),
				"harness_platform_connector_kubernetes_cloud_cost":       connector.ResourceConnectorKubernetesCloudCost(),
				"harness_platform_connector_azure_cloud_cost":            connector.ResourceConnectorAzureCloudCost(),
				"harness_platform_connector_appdynamics":                 connector.ResourceConnectorAppDynamics(),
				"harness_platform_connector_elasticsearch":               connector.ResourceConnectorElasticSearch(),
				"harness_platform_connector_artifactory":                 cdng_connector_artifactRepositories.ResourceConnectorArtifactory(),
				"harness_platform_connector_azure_artifacts":             cdng_connector_artifactRepositories.ResourceConnectorAzureArtifacts(),
				"harness_platform_connector_aws_secret_manager":          pl_secretManagers.ResourceConnectorAwsSM(),
				"harness_platform_connector_aws":                         cdng_connector_cloudProviders.ResourceConnectorAws(),
				"harness_platform_connector_anthropic_model":             connector.ResourceConnectorAnthropicModel(),
				"harness_platform_connector_awscc":                       connector.ResourceConnectorAwsCC(),
				"harness_platform_connector_awskms":                      pl_secretManagers.ResourceConnectorAwsKms(),
				"harness_platform_connector_azure_repo":                  cdng_connector_codeRepositories.ResourceConnectorAzureRepo(),
				"harness_platform_connector_bitbucket":                   cdng_connector_codeRepositories.ResourceConnectorBitbucket(),
				"harness_platform_connector_customhealthsource":          connector.ResourceConnectorCustomHealthSource(),
				"harness_platform_connector_datadog":                     connector.ResourceConnectorDatadog(),
				"harness_platform_connector_docker":                      cdng_connector_artifactRepositories.ResourceConnectorDocker(),
				"harness_platform_connector_jdbc":                        connector.ResourceConnectorJDBC(),
				"harness_platform_connector_dynatrace":                   connector.ResourceConnectorDynatrace(),
				"harness_platform_connector_gcp":                         cdng_connector_cloudProviders.ResourceConnectorGcp(),
				"harness_platform_connector_gcp_kms":                     pl_secretManagers.ResourceConnectorGcpKms(),
				"harness_platform_connector_gcp_secret_manager":          pl_secretManagers.ResourceConnectorGCPSecretManager(),
				"harness_platform_connector_git":                         cdng_connector_codeRepositories.ResourceConnectorGit(),
				"harness_platform_connector_github":                      cdng_connector_codeRepositories.ResourceConnectorGithub(),
				"harness_platform_connector_gitlab":                      cdng_connector_codeRepositories.ResourceConnectorGitlab(),
				"harness_platform_connector_helm":                        cdng_connector_artifactRepositories.ResourceConnectorHelm(),
				"harness_platform_connector_oci_helm":                    cdng_connector_artifactRepositories.ResourceConnectorOciHelm(),
				"harness_platform_connector_jira":                        connector.ResourceConnectorJira(),
				"harness_platform_connector_jenkins":                     cdng_connector_artifactRepositories.ResourceConnectorJenkins(),
				"harness_platform_connector_kubernetes":                  cdng_connector_cloudProviders.ResourceConnectorK8s(),
				"harness_platform_connector_newrelic":                    connector.ResourceConnectorNewRelic(),
				"harness_platform_connector_nexus":                       cdng_connector_artifactRepositories.ResourceConnectorNexus(),
				"harness_platform_connector_openai_model":                connector.ResourceConnectorOpenAIModel(),
				"harness_platform_connector_pagerduty":                   connector.ResourceConnectorPagerDuty(),
				"harness_platform_connector_prometheus":                  connector.ResourceConnectorPrometheus(),
				"harness_platform_connector_rancher":                     cdng_connector_cloudProviders.ResourceConnectorK8sRancher(),
				"harness_platform_connector_splunk":                      connector.ResourceConnectorSplunk(),
				"harness_platform_connector_spot":                        cdng_connector_cloudProviders.ResourceConnectorSpot(),
				"harness_platform_connector_terraform_cloud":             cdng_connector_cloudProviders.ResourceConnectorTerraformCloud(),
				"harness_platform_connector_sumologic":                   connector.ResourceConnectorSumologic(),
				"harness_platform_connector_pdc":                         cdng_connector_cloudProviders.ResourceConnectorPdc(),
				"harness_platform_environment":                           cdng_environment.ResourceEnvironment(),
				"harness_platform_dashboard_folder":                      folders.ResourceDashboardFolder(),
				"harness_platform_dashboard_folders":                     folders.ResourceDashboardFolders(),
				"harness_platform_dashboards":                            dashboards.ResourceDashboards(),
				"harness_platform_db_schema":                             dbschema.ResourceDBSchema(),
				"harness_platform_db_instance":                           dbinstance.ResourceDBInstance(),
				"harness_platform_default_notification_template_set":     default_notification_template_set.ResourceDefaultNotificationTemplateSet(),
				"harness_platform_environment_group":                     cdng_environment_group.ResourceEnvironmentGroup(),
				"harness_platform_environment_clusters_mapping":          pl_environment_clusters_mapping.ResourceEnvironmentClustersMapping(),
				"harness_platform_environment_service_overrides":         cdng_environment_service_overrides.ResourceEnvironmentServiceOverrides(),
				"harness_platform_feature_flag":                          feature_flag.ResourceFeatureFlag(),
				"harness_platform_feature_flag_target_group":             feature_flag_target_group.ResourceFeatureFlagTargetGroup(),
				"harness_platform_feature_flag_target":                   feature_flag_target.ResourceFeatureFlagTarget(),
				"harness_platform_service_overrides_v2":                  cdng_service_overrides_v2.ResourceServiceOverrides(),
				"harness_platform_provider":                              pl_provider.ResourceProvider(),
				"harness_platform_overrides":                             cdng_overrides.ResourceOverrides(),
				"harness_platform_ff_api_key":                            ff_api_key.ResourceFFApiKey(),
				"harness_platform_gitops_agent":                          gitops_agent.ResourceGitopsAgent(),
				"harness_platform_gitops_agent_dr_promotion":             gitops_agent.ResourceGitopsAgentDrPromotion(),
				"harness_platform_gitops_applications":                   gitops_applications.ResourceGitopsApplication(),
				"harness_platform_gitops_applicationset":                 gitops_applicationsets.ResourceGitopsApplicationSet(),
				"harness_platform_gitops_cluster":                        gitops_cluster.ResourceGitopsCluster(),
				"harness_platform_gitops_gnupg":                          gitops_gnupg.ResourceGitopsGnupg(),
				"harness_platform_gitops_app_project_mapping":            gitops_project_mapping.ResourceGitopsAppProjectMapping(),
				"harness_platform_gitops_repository":                     gitops_repository.ResourceGitopsRepositories(),
				"harness_platform_gitops_app_project":                    gitops_project.ResourceProject(),
				"harness_platform_gitops_repo_cert":                      gitops_repo_cert.ResourceGitopsRepoCerts(),
				"harness_platform_gitops_repo_cred":                      gitops_repo_cred.ResourceGitopsRepoCred(),
				"harness_platform_infrastructure":                        cdng_infrastructure.ResourceInfrastructure(),
				"harness_platform_input_set":                             pipeline_input_set.ResourceInputSet(),
				"harness_platform_monitored_service":                     monitored_service.ResourceMonitoredService(),
				"harness_platform_organization":                          organization.ResourceOrganization(),
				"harness_platform_pipeline":                              pipeline.ResourcePipeline(),
				"harness_platform_trigger_pipeline":                      trigger_pipeline.ResourceTriggerPipeline(),
				"harness_platform_project":                               project.ResourceProject(),
				"harness_platform_service":                               cdng_service.ResourceService(),
				"harness_platform_user":                                  pl_user.ResourceUser(),
				"harness_platform_usergroup":                             usergroup.ResourceUserGroup(),
				"harness_platform_secret_text":                           secret.ResourceSecretText(),
				"harness_platform_secret_file":                           secret.ResourceSecretFile(),
				"harness_platform_secret_sshkey":                         secret.ResourceSecretSSHKey(),
				"harness_platform_secret_winrm":                          secret.ResourceSecretWinRM(),
				"harness_platform_roles":                                 roles.ResourceRoles(),
				"harness_platform_resource_group":                        resource_group.ResourceResourceGroup(),
				"harness_platform_authentication_settings":               authentication_settings.ResourceAuthenticationSettings(),
				"harness_platform_service_account":                       service_account.ResourceServiceAccount(),
				"harness_platform_login_settings":                        authentication_settings.ResourceLoginSettings(),
				"harness_platform_sso_oauth":                             authentication_settings.ResourceSSOOAuth(),
				"harness_platform_sso_saml":                              authentication_settings.ResourceSSOSAML(),
				"harness_platform_sso_ldap":                              authentication_settings.ResourceSSOLDAP(),
				"harness_platform_triggers":                              pipeline_triggers.ResourceTriggers(),
				"harness_platform_role_assignments":                      role_assignments.ResourceRoleAssignments(),
				"harness_platform_variables":                             cdng_variables.ResourceVariables(),
				"harness_platform_connector_vault":                       pl_secretManagers.ResourceConnectorVault(),
				"harness_platform_filters":                               cdng_filters.ResourceFilters(),
				"harness_platform_pipeline_filters":                      pipeline_filters.ResourcePipelineFilters(),
				"harness_platform_ccm_filters":                           ccm_filters.ResourceCCMFilters(),
				"harness_platform_template_filters":                      pipeline_template_filters.ResourceTemplateFilters(),
				"harness_add_user_to_group":                              user.ResourceAddUserToGroup(),
				"harness_application_gitsync":                            application.ResourceApplicationGitSync(),
				"harness_application":                                    application.ResourceApplication(),
				"harness_delegate_approval":                              delegate.ResourceDelegateApproval(),
				"harness_cloudprovider_aws":                              cloudprovider.ResourceCloudProviderAws(),
				"harness_cloudprovider_azure":                            cloudprovider.ResourceCloudProviderAzure(),
				"harness_cloudprovider_datacenter":                       cloudprovider.ResourceCloudProviderDataCenter(),
				"harness_cloudprovider_gcp":                              cloudprovider.ResourceCloudProviderGcp(),
				"harness_cloudprovider_kubernetes":                       cloudprovider.ResourceCloudProviderK8s(),
				"harness_cloudprovider_spot":                             cloudprovider.ResourceCloudProviderSpot(),
				"harness_cloudprovider_tanzu":                            cloudprovider.ResourceCloudProviderTanzu(),
				"harness_encrypted_text":                                 secrets.ResourceEncryptedText(),
				"harness_environment":                                    environment.ResourceEnvironment(),
				"harness_git_connector":                                  cd_connector.ResourceGitConnector(),
				"harness_infrastructure_definition":                      environment.ResourceInfraDefinition(),
				"harness_service_ami":                                    service.ResourceAMIService(),
				"harness_service_aws_codedeploy":                         service.ResourceAWSCodeDeployService(),
				"harness_service_aws_lambda":                             service.ResourceAWSLambdaService(),
				"harness_service_ecs":                                    service.ResourceECSService(),
				"harness_service_helm":                                   service.ResourceHelmService(),
				"harness_service_kubernetes":                             service.ResourceKubernetesService(),
				"harness_service_ssh":                                    service.ResourceSSHService(),
				"harness_service_tanzu":                                  service.ResourcePCFService(),
				"harness_service_winrm":                                  service.ResourceWinRMService(),
				"harness_platform_slo":                                   slo.ResourceSloService(),
				"harness_platform_notification_rule":                     notification_rule.ResourceNotificationRuleService(),
				"harness_platform_central_notification_channel":          central_notification_channel.ResourceCentralNotificationChannel(),
				"harness_platform_central_notification_rule":             central_notification_rule.ResourceCentralNotificationRule(),
				"harness_platform_pipeline_central_notification_rule":    central_notification_rule.ResourcePipelineCentralNotificationRule(),
				"harness_ssh_credential":                                 secrets.ResourceSSHCredential(),
				"harness_user_group":                                     user.ResourceUserGroup(),
				"harness_user_group_permissions":                         user.ResourceUserGroupPermissions(),
				"harness_user":                                           user.ResourceUser(),
				"harness_yaml_config":                                    yamlconfig.ResourceYamlConfig(),
				"harness_platform_connector_azure_cloud_provider":        cdng_connector_cloudProviders.ResourceConnectorAzureCloudProvider(),
				"harness_platform_connector_tas":                         cdng_connector_cloudProviders.ResourceConnectorTas(),
				"harness_platform_policy":                                policy.ResourcePolicy(),
				"harness_platform_policyset":                             policyset.ResourcePolicyset(),
				"harness_platform_manual_freeze":                         cdng_manual_freeze.ResourceManualFreeze(),
				"harness_platform_connector_service_now":                 connector.ResourceConnectorServiceNow(),
				"harness_platform_apikey":                                pl_apikey.ResourceApiKey(),
				"harness_platform_token":                                 pl_token.ResourceToken(),
				"harness_autostopping_rule_vm":                           as_rule.ResourceVMRule(),
				"harness_autostopping_rule_rds":                          as_rule.ResourceRDSRule(),
				"harness_autostopping_rule_ecs":                          as_rule.ResourceECSRule(),
				"harness_autostopping_rule_scale_group":                  as_rule.ResourceScaleGroupRule(),
				"harness_autostopping_rule_k8s":                          as_rule.ResourceK8sRule(),
				"harness_platform_file_store_file":                       cdng_file_store.ResourceFileStoreNodeFile(),
				"harness_platform_file_store_folder":                     cdng_file_store.ResourceFileStoreNodeFolder(),
				"harness_autostopping_azure_proxy":                       load_balancer.ResourceAzureProxy(),
				"harness_autostopping_aws_proxy":                         load_balancer.ResourceAWSProxy(),
				"harness_autostopping_gcp_proxy":                         load_balancer.ResourceGCPProxy(),
				"harness_autostopping_aws_alb":                           load_balancer.ResourceAwsALB(),
				"harness_autostopping_azure_gateway":                     load_balancer.ResourceAzureGateway(),
				"harness_autostopping_schedule":                          schedule.ResourceVMRule(),
				"harness_autostopping_alert":                             as_alert.ResourceAlert(),
				"harness_platform_delegatetoken":                         pl_delegatetoken.ResourceDelegateToken(),
				"harness_platform_workspace":                             workspace.ResourceWorkspace(),
				"harness_platform_iacm_default_pipeline":                 iacm.ResourceIacmDefaultPipeline(),
				"harness_platform_iacm_default_pipeline_destroy":         iacm.ResourceIacmDefaultPipelineDestroy(),
				"harness_platform_iacm_workspace_template":               iacm.ResourceIacmWorkspaceTemplate(),
				"harness_platform_iacm_workspace_drift_config":           iacm.ResourceIacmWorkspaceDriftConfig(),
				"harness_platform_iacm_ansible_inventory":                ansible_inventory.ResourceAnsibleInventory(),
				"harness_platform_iacm_ansible_playbook":                 ansible_playbook.ResourceAnsiblePlaybook(),
				"harness_platform_ip_allowlist":                          ip_allowlist.ResourceIPAllowlist(),
				"harness_platform_setting":                               setting.ResourceSetting(),
				"harness_platform_repo":                                  repo.ResourceRepo(),
				"harness_platform_repo_rule_branch":                      repo_rule_branch.ResourceRepoBranchRule(),
				"harness_platform_repo_webhook":                          repo_webhook.ResourceRepoWebhook(),
				"harness_platform_connector_custom_secret_manager":       pl_secretManagers.ResourceConnectorCSM(),
				"harness_platform_gitx_webhook":                          pipeline_gitx.ResourceWebhook(),
				"harness_governance_rule_enforcement":                    governance_enforcement.ResourceRuleEnforcement(),
				"harness_governance_rule":                                governance_rule.ResourceRule(),
				"harness_governance_rule_set":                            governance_rule_set.ResourceRuleSet(),
				"harness_cluster_orchestrator":                           cluster_orchestrator.ResourceClusterOrchestrator(),
				"harness_cluster_orchestrator_config":                    cluster_orchestrator.ResourceClusterOrchestratorConfig(),
				"harness_platform_infra_module":                          module_registry.ResourceInfraModule(),
				"harness_platform_infra_module_testing":                  module_registry_testing.ResourceInfraModuleTesting(),
				"harness_platform_infra_provider":                        provider_registry.ResourceInfraProvider(),
				"harness_platform_infra_provider_version":                provider_registry.ResourceInfraProviderVersion(),
				"harness_platform_infra_provider_version_file":           provider_registry.ResourceInfraProviderVersionFile(),
				"harness_platform_infra_provider_version_publish":        provider_registry.ResourceInfraProviderVersionPublish(),
				"harness_platform_infra_provider_signing_key":            provider_registry.ResourceInfraProviderSigningKey(),
				"harness_chaos_infrastructure":                           infrastructure.ResourceChaosInfrastructure(),
				"harness_chaos_infrastructure_v2":                        chaos_infrastructure_v2.ResourceChaosInfrastructureV2(),
				"harness_chaos_image_registry":                           image_registry.ResourceChaosImageRegistry(),
				"harness_chaos_hub":                                      chaos_hub.ResourceChaosHub(),
				"harness_chaos_hub_sync":                                 chaos_hub.ResourceChaosHubSync(),
				"harness_chaos_hub_v2":                                   chaos_hub_v2.ResourceChaosHubV2(),
				"harness_chaos_action_template":                          action_template.ResourceActionTemplate(),
				"harness_chaos_probe_template":                           probe_template.ResourceProbeTemplate(),
				"harness_chaos_fault_template":                           fault_template.ResourceFaultTemplate(),
				"harness_chaos_experiment_template":                      experiment_template.ResourceExperimentTemplate(),
				"harness_chaos_experiment":                               experiment.ResourceChaosExperiment(),
				"harness_chaos_pipeline_scan":                            chaos_scan.ResourceChaosPipelineScan(),
				"harness_chaos_infrastructure_scan":                      chaos_scan.ResourceChaosInfrastructureScan(),
				"harness_chaos_load_test":                                chaos_loadtest.ResourceChaosLoadTest(),
				"harness_chaos_composite_load_test":                      chaos_loadtest.ResourceChaosCompositeLoadTest(),
				"harness_chaos_load_test_template":                       chaos_loadtest.ResourceChaosLoadTestTemplate(),
				"harness_chaos_load_test_template_revision":              chaos_loadtest.ResourceChaosLoadTestTemplateRevision(),
				"harness_chaos_service_onboarding":                       chaos_onboarding.ResourceChaosServiceOnboarding(),
				"harness_chaos_onboarding_service":                       chaos_onboarding.ResourceChaosOnboardingService(),
				"harness_chaos_security_governance_condition":            chaos_security_governance.ResourceChaosSecurityGovernanceCondition(),
				"harness_chaos_security_governance_rule":                 chaos_security_governance.ResourceChaosSecurityGovernanceRule(),
				"harness_chaos_security_governance_condition_v3":         chaos_security_governance_v3.ResourceChaosSecurityGovernanceConditionV3(),
				"harness_chaos_security_governance_rule_v3":              chaos_security_governance_v3.ResourceChaosSecurityGovernanceRuleV3(),
				"harness_service_discovery_agent":                        service_discovery_agent.ResourceServiceDiscoveryAgent(),
				"harness_service_discovery_setting":                      service_discovery_setting.ResourceSetting(),
				"harness_platform_har_registry":                          har_registry.ResourceRegistry(),
				"harness_platform_har_lifecycle_rule":                    har_lifecycle.ResourceLifecycleRule(),
				"harness_platform_infra_variable_set":                    variable_set.ResourceVariableSet(),
				"harness_platform_gitops_filters":                        gitops_filters.ResourceGitOpsFilters(),
				"harness_platform_idp_catalog_entity":                    idp_resource.ResourceCatalogEntity(),
				"harness_platform_idp_environment_blueprint":             idp_resource.ResourceEnvironmentBlueprint(),
				"harness_platform_idp_environment":                       idp_resource.ResourceEnvironment(),
				"harness_platform_idp_plugin":                            idp_resource.ResourcePlugin(),
				"harness_platform_idp_scorecard":                         idp_resource.ResourceScorecard(),
				"harness_platform_idp_scorecard_check":                   idp_resource.ResourceScorecardCheck(),
				"harness_platform_idp_integration":                       idp_resource.ResourceIntegration(),
				"harness_platform_idp_integration_kind_mapping":          idp_resource.ResourceIntegrationKindMapping(),
				"harness_platform_default_images":                        default_images.ResourceDefaultImages(),
				"harness_time_sleep":                                     time_sleep.ResourceTimeSleep(),
			},
		}

		p.ConfigureContextFunc = configure(version, p)

		return p
	}
}

func getHttpClient(logger *logrus.Logger) *retryablehttp.Client {
	httpClient := retryablehttp.NewClient()
	httpClient.HTTPClient.Transport = logging.NewTransport(harness.SDKName, logger, cleanhttp.DefaultPooledClient().Transport)
	httpClient.RetryMax = 10
	return httpClient
}

func getOpenApiHttpClient(logger *logrus.Logger) *retryablehttp.Client {
	httpClient := retryablehttp.NewClient()
	httpClient.HTTPClient.Transport = openapi_client_logging.NewTransport(harness.SDKName, logger, cleanhttp.DefaultPooledClient().Transport)
	httpClient.RetryMax = 10
	return httpClient
}

func getCDClient(d *schema.ResourceData, version string) *cd.ApiClient {
	cfg := cd.DefaultConfig()
	cfg.AccountId = d.Get("account_id").(string)
	cfg.Endpoint = d.Get("endpoint").(string)
	cfg.APIKey = d.Get("api_key").(string)
	cfg.UserAgent = fmt.Sprintf("terraform-provider-harness-%s", version)
	cfg.HTTPClient = getHttpClient(cfg.Logger)
	cfg.DebugLogging = logging.IsDebugOrHigher(cfg.Logger)

	client, err := cd.NewClient(cfg)

	if err != nil {
		log.Printf("[WARN] error creating CD client: %s", err)
	}

	return client
}

func getPLClient(d *schema.ResourceData, version string) *nextgen.APIClient {
	return newPLClient(d.Get("account_id").(string), d.Get("endpoint").(string), d.Get("platform_api_key").(string), version)
}

func newPLClient(accountId, endpoint, platformApiKey, version string) *nextgen.APIClient {
	cfg := nextgen.NewConfiguration()
	client := nextgen.NewAPIClient(&nextgen.Configuration{
		AccountId:    accountId,
		BasePath:     endpoint,
		ApiKey:       platformApiKey,
		UserAgent:    fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:   getHttpClient(cfg.Logger),
		DebugLogging: logging.IsDebugOrHigher(cfg.Logger),
	})

	return client
}

func getDBOpsClient(d *schema.ResourceData, version string) *dbops.APIClient {
	client := dbops.NewAPIClient(&dbops.Configuration{
		AccountId: d.Get("account_id").(string),
		BasePath:  d.Get("endpoint").(string),
		ApiKey:    d.Get("platform_api_key").(string),
		UserAgent: fmt.Sprintf("terraform-provider-harness-platform-%s", version),
	})

	return client
}

func getClient(d *schema.ResourceData, version string) *openapi_client_nextgen.APIClient {
	cfg := openapi_client_nextgen.NewConfiguration()
	client := openapi_client_nextgen.NewAPIClient(&openapi_client_nextgen.Configuration{
		AccountId:    d.Get("account_id").(string),
		BasePath:     d.Get("endpoint").(string),
		ApiKey:       d.Get("platform_api_key").(string),
		UserAgent:    fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:   getOpenApiHttpClient(cfg.Logger),
		DebugLogging: openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})

	return client
}

func getCodeClient(d *schema.ResourceData, version string) *code.APIClient {
	cfg := code.NewConfiguration()
	client := code.NewAPIClient(&code.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      d.Get("endpoint").(string) + "/code/api/v1", // todo: this should be fixed in go sdk later
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:    getOpenApiHttpClient(cfg.Logger),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)}, // todo: this should be fixed in go sdk later
		DebugLogging:  openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})
	return client
}

func getChaosClient(d *schema.ResourceData, version string) *chaos.APIClient {
	client := chaos.NewAPIClient(&chaos.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      d.Get("endpoint").(string) + "/chaos/manager/api", // check if this can be taken from sdk
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)},
	})
	return client
}

func getLoadTestClient(d *schema.ResourceData, version string) *sdkloadtest.APIClient {
	client := sdkloadtest.NewAPIClient(&sdkloadtest.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      d.Get("endpoint").(string) + "/loadTest/manager/api",
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)},
	})
	return client
}

func getServiceDiscoveryClient(d *schema.ResourceData, version string) *svcdiscovery.APIClient {
	client := svcdiscovery.NewAPIClient(&svcdiscovery.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      d.Get("endpoint").(string) + "/servicediscovery", // check if this can be taken from sdk
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)},
	})
	return client
}

func getHarClient(d *schema.ResourceData, version string) *har.APIClient {
	cfg := har.NewConfiguration()
	endpoint := d.Get("endpoint").(string)
	client := har.NewAPIClient(&har.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      endpoint + "/har/api/v1",
		BasePathV3:    endpoint + "/har/api/v3",
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:    getOpenApiHttpClient(cfg.Logger),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)},
		DebugLogging:  openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})
	return client
}

func getIDPClient(d *schema.ResourceData, version string) *idp.APIClient {
	cfg := idp.NewConfiguration()
	client := idp.NewAPIClient(&idp.Configuration{
		AccountId:    d.Get("account_id").(string),
		BasePath:     d.Get("endpoint").(string),
		ApiKey:       d.Get("platform_api_key").(string),
		UserAgent:    fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:   getOpenApiHttpClient(cfg.Logger),
		DebugLogging: openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})
	return client
}

func getPOClient(d *schema.ResourceData, version string) *po.APIClient {
	cfg := po.NewConfiguration()
	client := po.NewAPIClient(&po.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      d.Get("endpoint").(string) + "/po",
		ApiKey:        d.Get("platform_api_key").(string),
		UserAgent:     fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:    getOpenApiHttpClient(cfg.Logger),
		DefaultHeader: map[string]string{"X-Api-Key": d.Get("platform_api_key").(string)},
		DebugLogging:  openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})
	return client
}

func getLDAPClient(d *schema.ResourceData, version string) *ldap.APIClient {
	cfg := ldap.NewConfiguration()
	client := ldap.NewAPIClient(&ldap.Configuration{
		AccountId:    d.Get("account_id").(string),
		BasePath:     d.Get("endpoint").(string),
		ApiKey:       d.Get("platform_api_key").(string),
		UserAgent:    fmt.Sprintf("terraform-provider-harness-platform-%s", version),
		HTTPClient:   getOpenApiHttpClient(cfg.Logger),
		DebugLogging: openapi_client_logging.IsDebugOrHigher(cfg.Logger),
	})
	return client
}

func resolveFMEAdminAPIEndpoint(endpoint, override string) (string, error) {
	if override != "" {
		return override, nil
	}

	endpoint = strings.TrimRight(endpoint, "/")
	if !strings.HasSuffix(endpoint, "/gateway") {
		return "", fmt.Errorf("cannot derive FME admin API endpoint from %q: endpoint must end in /gateway", endpoint)
	}

	return strings.TrimSuffix(endpoint, "/gateway") + "/fme", nil
}

// getSplitClient returns a Split API client for FME resources using account_id and platform_api_key.
func getSplitClient(d *schema.ResourceData, version, basePath string) *split.APIClient {
	apiKey := d.Get("platform_api_key").(string)
	cfg := &split.Configuration{
		AccountId:     d.Get("account_id").(string),
		BasePath:      basePath,
		ApiKey:        apiKey,
		UserAgent:     fmt.Sprintf("terraform-provider-harness-%s", version),
		HTTPClient:    nil, // Split SDK creates client with rate-limit/retry transport
		DefaultHeader: map[string]string{"X-Api-Key": apiKey},
	}
	return split.NewAPIClient(cfg)
}

// Setup the client for interacting with the Harness API
func configure(version string, p *schema.Provider) func(context.Context, *schema.ResourceData) (interface{}, diag.Diagnostics) {
	return func(ctx context.Context, d *schema.ResourceData) (interface{}, diag.Diagnostics) {
		var diags diag.Diagnostics

		if _, errs := validateImportStrategy(d.Get("import_strategy"), "import_strategy"); len(errs) > 0 {
			return nil, diag.FromErr(errs[0])
		}
		endpoint := d.Get("endpoint").(string)
		fmeAdminAPIEndpointOverride := d.Get("fme_admin_api_endpoint").(string)
		accountId := d.Get("account_id").(string)
		apiKey := d.Get("api_key").(string)
		platformApiKey := d.Get("platform_api_key").(string)

		// Validate endpoint URL format
		parsedURL, err := url.Parse(endpoint)
		if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
			return nil, diag.Errorf(
				"Invalid Harness API endpoint %q. The endpoint must be a valid URL with a scheme (http/https) and host. "+
					"Example: https://app.harness.io/gateway. "+
					"This can be set using the 'endpoint' provider attribute or the %s environment variable.",
				endpoint, helpers.EnvVars.Endpoint.String(),
			)
		}

		if accountId == "" {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Harness account_id is not configured",
				Detail: fmt.Sprintf(
					"The account_id is not set. Most Harness resources require an account_id to function correctly. "+
						"Set it in the provider configuration or via the %s environment variable.",
					helpers.EnvVars.AccountId.String(),
				),
			})
		}

		if apiKey == "" && platformApiKey == "" {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "No Harness API key configured",
				Detail: fmt.Sprintf(
					"Neither api_key nor platform_api_key is set. API operations will fail without authentication. "+
						"Set platform_api_key (env: %s) for NextGen/Platform resources or api_key (env: %s) for FirstGen resources. "+
						"See https://registry.terraform.io/providers/harness/harness/latest/docs#api_key-1 for more details.",
					helpers.EnvVars.PlatformApiKey.String(), helpers.EnvVars.ApiKey.String(),
				),
			})
		}

		fmeAdminAPIEndpoint, fmeAdminAPIEndpointErr := resolveFMEAdminAPIEndpoint(endpoint, fmeAdminAPIEndpointOverride)

		session := &internal.Session{
			AccountId:                accountId,
			Endpoint:                 endpoint,
			ImportStrategy:           d.Get("import_strategy").(string),
			CDClient:                 getCDClient(d, version),
			PLClient:                 getPLClient(d, version),
			Client:                   getClient(d, version),
			CodeClient:               getCodeClient(d, version),
			DBOpsClient:              getDBOpsClient(d, version),
			ChaosClient:              getChaosClient(d, version),
			LoadTestClient:           getLoadTestClient(d, version),
			SDClient:                 getServiceDiscoveryClient(d, version),
			FMEAdminAPIEndpointError: fmeAdminAPIEndpointErr,
			HARClient:                getHarClient(d, version),
			IDPClient:                getIDPClient(d, version),
			POClient:                 getPOClient(d, version),
			LDAPClient:               getLDAPClient(d, version),
		}
		if fmeAdminAPIEndpointErr == nil {
			session.SplitClient = getSplitClient(d, version, fmeAdminAPIEndpoint)
		}

		return session, diags
	}
}

func validateImportStrategy(v interface{}, k string) (warnings []string, errors []error) {
	val := v.(string)
	switch val {
	case "", internal.ImportStrategyAutoImportIfExists, internal.ImportStrategyDiffIfExists:
		// valid
	default:
		errors = append(errors, fmt.Errorf(
			"%q: invalid import_strategy %q; accepted values are %q and %q",
			k, val, internal.ImportStrategyAutoImportIfExists, internal.ImportStrategyDiffIfExists,
		))
	}
	return warnings, errors
}
