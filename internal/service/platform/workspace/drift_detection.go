package workspace

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var driftStartTimePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// isDriftDaysUnit reports whether the schedule runs once every N days. The backend only applies
// start_time to a days schedule and ignores it for every other unit.
func isDriftDaysUnit(unit string) bool {
	return strings.EqualFold(strings.TrimSpace(unit), "days")
}

func driftDetectionSchema() *schema.Schema {
	return &schema.Schema{
		Description: "Automated drift detection schedule for the workspace. Removing the block disables the schedule. " +
			"Do not also manage the same workspace with `harness_platform_iacm_workspace_drift_config`. " +
			"The block is read back only when it is declared, so a schedule created outside this resource is not imported into it.",
		Type:     schema.TypeList,
		Optional: true,
		MaxItems: 1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"enabled": {
					Description: "Whether the drift schedule is enabled. Set to `false` to keep the block but disable the schedule.",
					Type:        schema.TypeBool,
					Optional:    true,
					Default:     true,
				},
				"pipeline_id": {
					Description: "Identifier of the pipeline that runs the drift check. Set it to the same value as `default_pipelines.drift`: " +
						"the backend stores the drift pipeline there, and a workspace update that omits it disables the schedule.",
					Type:     schema.TypeString,
					Required: true,
				},
				"run_every": {
					Description: "Run drift detection every N units.",
					Type:        schema.TypeInt,
					Required:    true,
				},
				"run_every_unit": {
					Description: "Unit for `run_every`. Valid values: `seconds` (1-59), `minutes` (1-59), `hours` (1-24), `days` (1-31).",
					Type:        schema.TypeString,
					Required:    true,
				},
				"start_time": {
					Description: "Time of day (HH:MM, 24-hour, UTC) at which a days schedule runs. Only valid when `run_every_unit` is `days`. " +
						"When omitted, the backend runs a days schedule at 00:00 UTC.",
					Type:     schema.TypeString,
					Optional: true,
					Computed: true,
					ValidateFunc: validation.StringMatch(driftStartTimePattern,
						"start_time must be HH:MM in 24-hour UTC time, for example 06:00"),
				},
				"trigger_id": {
					Description: "Trigger identifier assigned by the backend when the schedule is enabled.",
					Type:        schema.TypeString,
					Computed:    true,
				},
			},
		},
	}
}

// driftDetectionCustomizeDiff rejects a start_time the backend would silently ignore.
func driftDetectionCustomizeDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	rawConfig := d.GetRawConfig()
	if rawConfig.IsNull() || !rawConfig.IsKnown() {
		return nil
	}
	blocks := rawConfig.GetAttr("drift_detection")
	if blocks.IsNull() || !blocks.IsKnown() || blocks.LengthInt() == 0 {
		return nil
	}
	block := blocks.AsValueSlice()[0]
	unit, startTime := block.GetAttr("run_every_unit"), block.GetAttr("start_time")
	if !unit.IsKnown() || unit.IsNull() || !startTime.IsKnown() || startTime.IsNull() {
		return nil
	}
	if !isDriftDaysUnit(unit.AsString()) {
		return fmt.Errorf("drift_detection.start_time is only supported when run_every_unit is \"days\"")
	}
	return nil
}

func driftDetectionBlock(d *schema.ResourceData) (map[string]interface{}, bool) {
	blocks, _ := d.Get("drift_detection").([]interface{})
	if len(blocks) == 0 || blocks[0] == nil {
		return nil, false
	}
	return blocks[0].(map[string]interface{}), true
}

// driftDetectionRequestBody builds the upsert payload. start_time is sent only for a days schedule,
// where an empty value lets the backend use its 00:00 UTC default.
func driftDetectionRequestBody(provisioner string, block map[string]interface{}) nextgen.IacmWorkspaceDriftConfigRequestBody {
	body := nextgen.IacmWorkspaceDriftConfigRequestBody{
		PipelineId:   block["pipeline_id"].(string),
		Provisioner:  provisioner,
		RunEvery:     int32(block["run_every"].(int)),
		RunEveryUnit: block["run_every_unit"].(string),
	}
	if isDriftDaysUnit(body.RunEveryUnit) {
		body.StartTime = block["start_time"].(string)
	}
	return body
}

// syncDriftDetection makes the remote schedule match the drift_detection block, in two phases around
// the workspace write. Disabling the schedule clears default_pipelines.drift on the backend, so it
// runs before the workspace write, which then restores that pipeline. Enabling runs after it, on
// every update and not only when the block changed: a workspace write whose default_pipelines omits
// the drift pipeline disables the schedule, so it has to be re-asserted.
func syncDriftDetection(ctx context.Context, c *nextgen.APIClient, d *schema.ResourceData, afterWorkspaceWrite bool) diag.Diagnostics {
	block, ok := driftDetectionBlock(d)
	enable := ok && block["enabled"].(bool)
	if enable != afterWorkspaceWrite {
		return nil
	}
	if !enable {
		if ok || d.HasChange("drift_detection") {
			return disableDriftDetection(ctx, c, d)
		}
		return nil
	}
	httpResp, err := c.IacmWorkspaceDriftConfigApi.UpsertIacmWorkspaceDriftConfig(
		ctx, c.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string), d.Get("identifier").(string),
		driftDetectionRequestBody(d.Get("provisioner_type").(string), block),
	)
	if httpResp != nil && httpResp.Body != nil {
		defer httpResp.Body.Close()
	}
	if err != nil {
		return parseError(err, httpResp)
	}
	return nil
}

func disableDriftDetection(ctx context.Context, c *nextgen.APIClient, d *schema.ResourceData) diag.Diagnostics {
	httpResp, err := c.IacmWorkspaceDriftConfigApi.DisableIacmWorkspaceDriftConfig(
		ctx, c.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string), d.Get("identifier").(string),
		d.Get("provisioner_type").(string),
	)
	if httpResp != nil && httpResp.Body != nil {
		defer httpResp.Body.Close()
	}
	if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
		return parseError(err, httpResp)
	}
	return nil
}

// readDriftDetection refreshes the drift_detection block from the backend. It does nothing when the
// block is not declared, so a schedule managed by harness_platform_iacm_workspace_drift_config
// never shows up as a diff on the workspace.
func readDriftDetection(ctx context.Context, c *nextgen.APIClient, d *schema.ResourceData) diag.Diagnostics {
	block, ok := driftDetectionBlock(d)
	if !ok {
		return nil
	}
	got, httpResp, err := c.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(
		ctx, c.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string), d.Get("identifier").(string),
		d.Get("provisioner_type").(string),
	)
	if httpResp != nil && httpResp.Body != nil {
		defer httpResp.Body.Close()
	}
	if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
		return parseError(err, httpResp)
	}

	// A disabled schedule keeps the configured values so that enabled = false stays stable.
	enabled := err == nil && got.Enabled
	block["enabled"] = enabled
	if enabled {
		block["pipeline_id"] = got.PipelineId
		block["run_every"] = int(got.RunEvery)
		block["run_every_unit"] = got.RunEveryUnit
		block["start_time"] = ""
		if isDriftDaysUnit(got.RunEveryUnit) {
			block["start_time"] = got.StartTime
		}
		block["trigger_id"] = got.TriggerId
	}
	if err := d.Set("drift_detection", []interface{}{block}); err != nil {
		return diag.FromErr(err)
	}
	return nil
}
