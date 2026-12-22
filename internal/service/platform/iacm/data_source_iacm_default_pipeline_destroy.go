package iacm

import (
	"fmt"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourceIacmDefaultPipelineDestroy() *schema.Resource {
	ds, err := resourcebuilder.NewDataSourceProvider(resourcebuilder.DataSourceProviderDefinition{
		Description:      "Read the effective IaCM workspace destruction schedule, including inherited project settings and explicit workspace opt-outs.",
		Schema:           destroySettingsSchema(true),
		GetResourceID:    destroySettingsID,
		ReadApiCallerFn:  readDestroySettings,
		ProviderImplData: destroyReadOptions{dataSource: true},
		ApplyStateMappings: func(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
			s := observed.(nextgen.IacmWorkspaceDestroySettingsResponse)
			if err := d.Set("enabled", s.Enabled); err != nil {
				return err
			}
			if err := d.Set("source", s.Source); err != nil {
				return err
			}
			return mapDestroySchedule(s, d)
		},
	})
	if err != nil {
		panic(fmt.Errorf("build IaCM destroy settings data source: %w", err))
	}
	return ds
}
