package contractv1

// ProviderFiles links one implementation to its contract tests. Both test
// fields can point to the same file. An empty field means no suite of that kind.
type ProviderFiles struct {
	Implementation string
	AcceptanceTest string
	UnitTest       string
}

// RegistryEntry groups the managed resource and data source by Terraform name.
type RegistryEntry struct {
	Name             string
	ResourceProvider ProviderFiles
	DataProvider     ProviderFiles
}

// Registry lists the implementations and tests migrated to contractv1.
var Registry = []RegistryEntry{
	{
		Name: "harness_platform_iacm_default_pipeline_destroy",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/resource_iacm_default_pipeline_destroy.go",
			AcceptanceTest: "internal/service/platform/iacm/resource_iacm_default_pipeline_destroy_test.go",
			UnitTest:       "internal/service/platform/iacm/resource_iacm_default_pipeline_destroy_test.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/data_source_iacm_default_pipeline_destroy.go",
			AcceptanceTest: "internal/service/platform/iacm/data_source_iacm_default_pipeline_destroy_test.go",
			UnitTest:       "internal/service/platform/iacm/data_source_iacm_default_pipeline_destroy_test.go",
		},
	},
	{
		Name: "harness_platform_iacm_workspace_drift_config",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/resource_iacm_workspace_drift_config.go",
			AcceptanceTest: "internal/service/platform/iacm/resource_iacm_workspace_drift_config_test.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/data_source_iacm_workspace_drift_config.go",
			AcceptanceTest: "internal/service/platform/iacm/data_source_iacm_workspace_drift_config_test.go",
		},
	},
	{
		Name: "harness_platform_organization",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/organization/resource_organization.go",
			AcceptanceTest: "internal/service/platform/organization/resource_organization_acc_test.go",
			UnitTest:       "internal/service/platform/organization/resource_organization_unit_test.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/organization/data_source_organization.go",
			AcceptanceTest: "internal/service/platform/organization/data_source_organization_acc_test.go",
			UnitTest:       "internal/service/platform/organization/data_source_organization_unit_test.go",
		},
	},
	{
		Name: "harness_platform_project",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/project/resource_project.go",
			AcceptanceTest: "internal/service/platform/project/resource_project_acc_test.go",
			UnitTest:       "internal/service/platform/project/resource_project_unit_test.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/project/data_source_project.go",
			AcceptanceTest: "internal/service/platform/project/data_source_project_acc_test.go",
			UnitTest:       "internal/service/platform/project/data_source_project_unit_test.go",
		},
	},
}
