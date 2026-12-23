package v1

// ProviderFiles identifies a v1 implementation by repository-relative path.
type ProviderFiles struct {
	Implementation string
}

// RegistryEntry groups the managed resource and data source by Terraform name.
type RegistryEntry struct {
	Name             string
	ResourceProvider ProviderFiles
	DataProvider     ProviderFiles
}

// Registry lists resource and data source implementations using resourcebuilder/v1.
var Registry = []RegistryEntry{
	{
		Name: "harness_platform_iacm_default_pipeline_destroy",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/resource_iacm_default_pipeline_destroy.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/data_source_iacm_default_pipeline_destroy.go",
		},
	},
	{
		Name: "harness_platform_iacm_workspace_drift_config",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/resource_iacm_workspace_drift_config.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/iacm/data_source_iacm_workspace_drift_config.go",
		},
	},
	{
		Name: "harness_platform_organization",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/organization/resource_organization.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/organization/data_source_organization.go",
		},
	},
	{
		Name: "harness_platform_project",
		ResourceProvider: ProviderFiles{
			Implementation: "internal/service/platform/project/resource_project.go",
		},
		DataProvider: ProviderFiles{
			Implementation: "internal/service/platform/project/data_source_project.go",
		},
	},
}
