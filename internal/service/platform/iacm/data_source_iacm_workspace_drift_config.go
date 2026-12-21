package iacm

import (
	"context"
	"fmt"
	"net/http"

	"github.com/harness/terraform-provider-harness/internal"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type workspaceDriftDataSourceState struct {
	Enabled      bool
	PipelineID   string
	RunEvery     int
	RunEveryUnit string
	StartTime    string
	TriggerID    string
}

func DataSourceIacmWorkspaceDriftConfig() *schema.Resource {
	resource, err := resourcebuilder.NewDataSourceProvider(resourcebuilder.DataSourceProviderDefinition{
		Description:        "Data source for retrieving IaCM workspace-level drift detection configuration.",
		Schema:             workspaceDriftDataSourceSchema(),
		ReadApiCallerFn:    readWorkspaceDriftDataSourceImpl,
		ApplyStateMappings: applyWorkspaceDriftDataSourceMappings,
		GetResourceID:      getWorkspaceDriftIDImpl,
	})
	if err != nil {
		panic(fmt.Errorf("build workspace drift data source: %w", err))
	}
	return resource
}

func workspaceDriftDataSourceSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"org_id": {Description: "Organization identifier where the project resides.",
			Type: schema.TypeString, Required: true},
		"project_id": {Description: "Project identifier where the workspace resides.",
			Type: schema.TypeString, Required: true},
		"workspace_id": {Description: "Workspace identifier to retrieve drift configuration for.",
			Type: schema.TypeString, Required: true},
		"provisioner_type": {Description: "Provisioner type to retrieve drift configuration for (terraform, opentofu, terragrunt, awscdk).", Type: schema.TypeString, Required: true},
		"pipeline_id": {Description: "Pipeline configured for drift detection.",
			Type: schema.TypeString, Computed: true},
		"run_every": {Description: "Repeat interval — run drift detection every N units.",
			Type: schema.TypeInt, Computed: true},
		"run_every_unit": {Description: "Unit for the run_every interval. Valid values: seconds (1–59), minutes (1–59), hours (1–24), days (1–31).", Type: schema.TypeString, Computed: true},
		"start_time": {Description: "Time of day (HH:MM, 24-hour, UTC) at which a days schedule runs. Empty for other units.",
			Type: schema.TypeString, Computed: true},
		"enabled": {Description: "Whether workspace-level drift automation is currently enabled.",
			Type: schema.TypeBool, Computed: true},
		"trigger_id": {Description: "Generated trigger identifier assigned by the backend when drift is enabled.",
			Type: schema.TypeString, Computed: true},
	}
}

func readWorkspaceDriftDataSourceImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {

	session, ok := meta.(*internal.Session)
	if !ok || session == nil {
		return nil, fmt.Errorf("expected non-nil *internal.Session, got %T", meta)
	}

	c, ctx := session.GetPlatformClientWithContext(ctx)
	org := d.Get("org_id").(string)
	project := d.Get("project_id").(string)
	workspace := d.Get("workspace_id").(string)
	provisioner := d.Get("provisioner_type").(string)
	result, httpResp, err := c.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(ctx, c.AccountId,
		org, project, workspace, provisioner)

	if httpResp != nil && httpResp.Body != nil {
		defer httpResp.Body.Close()
	}

	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("workspace drift config not found for org=%s project=%s workspace=%s provisioner=%s: %w", org, project, workspace, provisioner, err)
		}
		diagnostics := parseError(err, httpResp)
		if len(diagnostics) > 0 {
			return nil, fmt.Errorf("%s: %s: %w", diagnostics[0].Summary, diagnostics[0].Detail, err)
		}
		return nil, err
	}

	if !result.Enabled {
		return nil, fmt.Errorf("workspace drift config not found for org=%s project=%s workspace=%s provisioner=%s", org, project, workspace, provisioner)
	}

	return workspaceDriftDataSourceState{
		Enabled:      result.Enabled,
		PipelineID:   result.PipelineId,
		RunEvery:     int(result.RunEvery),
		RunEveryUnit: result.RunEveryUnit,
		StartTime:    driftStartTimeForUnit(result.RunEveryUnit, result.StartTime),
		TriggerID:    result.TriggerId,
	}, nil
}

func applyWorkspaceDriftDataSourceMappings(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
	state, ok := observed.(workspaceDriftDataSourceState)
	if !ok {
		return fmt.Errorf("expected workspaceDriftDataSourceState, got %T", observed)
	}
	for attr, val := range map[string]interface{}{
		"enabled":        state.Enabled,
		"pipeline_id":    state.PipelineID,
		"run_every":      state.RunEvery,
		"run_every_unit": state.RunEveryUnit,
		"start_time":     state.StartTime,
		"trigger_id":     state.TriggerID,
	} {
		if err := d.Set(attr, val); err != nil {
			return fmt.Errorf("set %s: %w", attr, err)
		}
	}
	return nil
}
