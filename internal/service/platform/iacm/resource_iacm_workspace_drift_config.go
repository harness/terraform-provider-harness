package iacm

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

type workspaceDriftImplData struct{}

type workspaceDriftState struct {
	Enabled      bool
	PipelineID   string
	RunEvery     int32
	RunEveryUnit string
	StartTime    string
	TriggerID    string
}

const (
	ResourceIacmWorkspaceDriftConfigDescription = "Resource for IaCM workspace-level drift detection configuration. " +
		"Do not also set `drift_detection` on `harness_platform_workspace` for the same workspace. " +
		"Updating a `harness_platform_workspace` that does not declare `default_pipelines.drift` disables this schedule, so declare it there."
)

// driftStartTimeForUnit returns startTime only for a days schedule. The backend can report a
// start_time for other units (24 hours reads back as 00:00), which the schedule does not use.
func driftStartTimeForUnit(unit, startTime string) string {
	if isDriftDaysUnit(unit) {
		return startTime
	}
	return ""
}

var driftStartTimePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// isDriftDaysUnit reports whether the schedule runs once every N days. The backend only applies
// start_time to a days schedule and ignores it for every other unit.
func isDriftDaysUnit(unit string) bool {
	return strings.EqualFold(strings.TrimSpace(unit), "days")
}

func ResourceIacmWorkspaceDriftConfig() *schema.Resource {

	resource, err := resourcebuilder.NewResourceProvider(resourcebuilder.ResourceProviderDefinition{
		Description: ResourceIacmWorkspaceDriftConfigDescription,
		Schema:      workspaceDriftSchema(),
		Import:      newWorkspaceDriftImportOp(),
		Create:      newWorkspaceDriftCreateOp(),
		Read:        newWorkspaceDriftReadOp(),
		Update:      newWorkspaceDriftUpdateOp(),
		Delete:      newWorkspaceDriftDeleteOp(),
	})
	if err != nil {
		panic(fmt.Sprintf("invalid IaCM workspace drift resource: %v", err))
	}
	resource.CustomizeDiff = workspaceDriftCustomizeDiff
	return resource
}

// workspaceDriftCustomizeDiff rejects a start_time the backend would silently ignore.
func workspaceDriftCustomizeDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	rawConfig := d.GetRawConfig()
	if !d.NewValueKnown("run_every_unit") || isDriftDaysUnit(d.Get("run_every_unit").(string)) ||
		!rawConfig.Type().IsObjectType() || rawConfig.IsNull() {
		return nil
	}
	if startTime := rawConfig.GetAttr("start_time"); !startTime.IsNull() && startTime.IsKnown() {
		return fmt.Errorf("start_time is only supported when run_every_unit is \"days\"")
	}
	return nil
}

func workspaceDriftReadAfterConverge() resourcebuilder.ReadOpApiDefinition {
	return resourcebuilder.ReadOpApiDefinition{
		ReadApiCallerFn:    readWorkspaceDriftImpl,
		HandleNotFoundFn:   workspaceDriftHandleNotFoundImpl,
		ApplyStateMappings: applyWorkspaceDriftCreateMappingsImpl,
		ProviderImplData:   &workspaceDriftImplData{},
	}
}

func newWorkspaceDriftCreateOp() resourcebuilder.CreateOpApiDefinition {
	return resourcebuilder.CreateOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.AsyncApiOp,
			ApiCallerFn: createWorkspaceDriftImpl,
			DesiredState: resourcebuilder.DesiredResourceState{
				Source:              resourcebuilder.SourceTerraformConfig,
				ToStateFromSourceFn: getWorkspaceDriftStateFromTerraformConfigImpl,
			},
			PollDefinition:    workspaceDriftPollDef(compareWorkspaceDriftCreateStateImpl),
			ReadAfterConverge: workspaceDriftReadAfterConverge(),
			ProviderImplData:  &workspaceDriftImplData{},
		},
		GetResourceID: getWorkspaceDriftIDImpl,
	}
}

func newWorkspaceDriftReadOp() resourcebuilder.ReadOpApiDefinition {
	return resourcebuilder.ReadOpApiDefinition{
		ReadApiCallerFn:    readWorkspaceDriftImpl,
		HandleNotFoundFn:   workspaceDriftHandleNotFoundImpl,
		ApplyStateMappings: applyWorkspaceDriftReadMappingsImpl,
		ProviderImplData:   &workspaceDriftImplData{},
	}
}

func newWorkspaceDriftUpdateOp() resourcebuilder.UpdateOpApiDefinition {
	return resourcebuilder.UpdateOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.AsyncApiOp,
			ApiCallerFn: createWorkspaceDriftImpl,
			DesiredState: resourcebuilder.DesiredResourceState{
				Source:              resourcebuilder.SourceTerraformConfig,
				ToStateFromSourceFn: getWorkspaceDriftStateFromTerraformConfigImpl,
			},
			PollDefinition:    workspaceDriftPollDef(compareWorkspaceDriftUpdateStateImpl),
			ReadAfterConverge: workspaceDriftReadAfterConverge(),
			ProviderImplData:  &workspaceDriftImplData{},
		},
	}
}

func newWorkspaceDriftDeleteOp() resourcebuilder.DeleteOpApiDefinition {
	return resourcebuilder.DeleteOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.AsyncApiOp,
			ApiCallerFn: deleteWorkspaceDriftImpl,
			DesiredState: resourcebuilder.DesiredResourceState{
				Source:              resourcebuilder.SourceTerraformConfig,
				ToStateFromSourceFn: getWorkspaceDriftDeleteDesiredStateImpl,
			},
			PollDefinition:   workspaceDriftPollDef(compareWorkspaceDriftDeleteStateImpl),
			ProviderImplData: &workspaceDriftImplData{},
		},
	}
}

func newWorkspaceDriftImportOp() resourcebuilder.ImportOpDefinition {
	return resourcebuilder.ImportOpDefinition{
		ImporterFn: workspaceDriftImporterImpl,
	}
}

func workspaceDriftPollDef(comparator resourcebuilder.ResourceStateComparatorFn) *resourcebuilder.PollDefinition {
	strategy, err := resourcebuilder.NewFixedDelayStrategy(
		500*time.Millisecond, // initialWait
		2*time.Second,        // pollInterval
		10*time.Second,       // eachPollTimeout
	)
	if err != nil {
		panic(fmt.Sprintf("invalid workspace drift poll strategy: %v", err))
	}
	def, err := resourcebuilder.NewPollDefinition(resourcebuilder.PollDefinitionParams{
		Strategy:               strategy,
		MaxAttempts:            0,
		MaxTimeout:             5 * time.Minute,
		PollFn:                 pollWorkspaceDriftImpl,
		ResourceComparatorFn:   comparator,
		CanReturnResourceState: false,
	})
	if err != nil {
		panic(fmt.Sprintf("invalid workspace drift poll definition: %v", err))
	}
	return &def
}

func workspaceDriftSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"org_id": {
			Description: "Organization identifier where the project resides.",
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
		},
		"project_id": {
			Description: "Project identifier where the workspace resides.",
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
		},
		"workspace_id": {
			Description: "Workspace identifier to configure drift detection for.",
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
		},
		"provisioner_type": {
			Description: "Provisioner type to enable drift detection for (terraform, opentofu, terragrunt, awscdk).",
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
		},
		"pipeline_id": {
			Description: "Pipeline to run for drift detection.",
			Type:        schema.TypeString,
			Required:    true,
		},
		"run_every": {
			Description: "Repeat interval — run drift detection every N units (see run_every_unit).",
			Type:        schema.TypeInt,
			Required:    true,
		},
		"run_every_unit": {
			Description: "Unit for the run_every interval. Valid values: seconds (1–59), minutes (1–59), hours (1–24), days (1–31).",
			Type:        schema.TypeString,
			Required:    true,
		},
		"start_time": {
			Description: "Time of day (HH:MM, 24-hour, UTC) at which a days schedule runs. Only valid when `run_every_unit` is `days`. When omitted, the backend runs a days schedule at 00:00 UTC.",
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			ValidateFunc: validation.StringMatch(driftStartTimePattern,
				"start_time must be HH:MM in 24-hour UTC time, for example 06:00"),
		},
		"enabled": {
			Description: "Whether workspace-level drift automation is currently enabled.",
			Type:        schema.TypeBool,
			Computed:    true,
		},
		"trigger_id": {
			Description: "Generated trigger identifier assigned by the backend when drift is enabled.",
			Type:        schema.TypeString,
			Computed:    true,
		},
	}
}

func applyWorkspaceDriftCreateMappingsImpl(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
	s, ok := observed.(workspaceDriftState)
	if !ok {
		return fmt.Errorf("applyWorkspaceDriftCreateMappingsImpl: unexpected state type %T", observed)
	}
	for attr, val := range map[string]interface{}{
		"enabled":        s.Enabled,
		"pipeline_id":    s.PipelineID,
		"run_every":      s.RunEvery,
		"run_every_unit": s.RunEveryUnit,
		"start_time":     s.StartTime,
		"trigger_id":     s.TriggerID,
	} {
		if err := d.Set(attr, val); err != nil {
			return fmt.Errorf("set %q: %w", attr, err)
		}
	}
	return nil
}

func applyWorkspaceDriftReadMappingsImpl(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
	return applyWorkspaceDriftCreateMappingsImpl(observed, d)
}

func applyWorkspaceDriftUpdateMappingsImpl(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
	return applyWorkspaceDriftCreateMappingsImpl(observed, d)
}

func workspaceDriftImporterImpl(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	parts := strings.Split(d.Id(), "/")
	if len(parts) != 4 {
		return nil, fmt.Errorf("invalid import ID %q: expected org_id/project_id/workspace_id/provisioner_type", d.Id())
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return nil, fmt.Errorf("invalid import ID %q: empty identity component", d.Id())
		}
	}
	if err := d.Set("org_id", parts[0]); err != nil {
		return nil, err
	}
	if err := d.Set("project_id", parts[1]); err != nil {
		return nil, err
	}
	if err := d.Set("workspace_id", parts[2]); err != nil {
		return nil, err
	}
	if err := d.Set("provisioner_type", parts[3]); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

func getWorkspaceDriftStateFromTerraformConfigImpl(d *schema.ResourceData) (resourcebuilder.ResourceState, error) {
	body := workspaceDriftRequestBody(d)
	return workspaceDriftState{
		PipelineID:   body.PipelineId,
		RunEvery:     body.RunEvery,
		RunEveryUnit: body.RunEveryUnit,
		StartTime:    body.StartTime,
	}, nil
}

// workspaceDriftRequestBody builds the upsert payload. start_time is sent only for a days schedule,
// where an empty value lets the backend use its 00:00 UTC default.
func workspaceDriftRequestBody(d *schema.ResourceData) nextgen.IacmWorkspaceDriftConfigRequestBody {
	body := nextgen.IacmWorkspaceDriftConfigRequestBody{
		PipelineId:   d.Get("pipeline_id").(string),
		Provisioner:  d.Get("provisioner_type").(string),
		RunEvery:     int32(d.Get("run_every").(int)),
		RunEveryUnit: d.Get("run_every_unit").(string),
	}
	body.StartTime = driftStartTimeForUnit(body.RunEveryUnit, d.Get("start_time").(string))
	return body
}

func getWorkspaceDriftDeleteDesiredStateImpl(_ *schema.ResourceData) (resourcebuilder.ResourceState, error) {
	return workspaceDriftState{Enabled: false}, nil
}

func unmarshalIacmErrMsg(err error) error {
	se, ok := err.(nextgen.GenericSwaggerError)
	if !ok {
		return err
	}
	iacmErr := nextgen.IacmError{}
	if jsonErr := json.Unmarshal(se.Body(), &iacmErr); jsonErr == nil && iacmErr.Message != "" {
		return fmt.Errorf("%s", iacmErr.Message)
	}
	return err
}

func createWorkspaceDriftImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, implData resourcebuilder.ResourceProviderImplData) error {
	if _, err := getWorkspaceDriftIDImpl(d); err != nil {
		return fmt.Errorf("validate workspace drift identity: %w", err)
	}
	_ = implData.(*workspaceDriftImplData)
	client, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	response, err := client.IacmWorkspaceDriftConfigApi.UpsertIacmWorkspaceDriftConfig(
		ctx, client.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string), d.Get("workspace_id").(string),
		workspaceDriftRequestBody(d),
	)
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err != nil {
		err = unmarshalIacmErrMsg(err)
		log.Printf("[ERROR] createWorkspaceDriftImpl: %v", err)
	}
	return err
}

func deleteWorkspaceDriftImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, implData resourcebuilder.ResourceProviderImplData) error {
	if _, err := getWorkspaceDriftIDImpl(d); err != nil {
		return fmt.Errorf("validate workspace drift identity: %w", err)
	}
	_ = implData.(*workspaceDriftImplData)
	client, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	response, err := client.IacmWorkspaceDriftConfigApi.DisableIacmWorkspaceDriftConfig(
		ctx, client.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string),
		d.Get("workspace_id").(string), d.Get("provisioner_type").(string),
	)
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err != nil {
		err = unmarshalIacmErrMsg(err)
		log.Printf("[ERROR] deleteWorkspaceDriftImpl: %v", err)
	}
	return err
}

func pollWorkspaceDriftImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, implData resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, resourcebuilder.PollErrorKind, error) {
	state, statusCode, err := readWorkspaceDriftWithStatus(ctx, d, meta, implData)
	if err != nil {
		// 4xx errors (except 429 Too Many Requests) are permanent — no point retrying.
		if statusCode >= 400 && statusCode < 500 && statusCode != http.StatusTooManyRequests {
			return nil, resourcebuilder.PollErrorTerminal, err
		}
		return nil, resourcebuilder.PollErrorRetryable, err
	}
	return state, resourcebuilder.PollErrorNone, nil
}

func readWorkspaceDriftImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, implData resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {
	state, _, err := readWorkspaceDriftWithStatus(ctx, d, meta, implData)
	return state, err
}

func readWorkspaceDriftWithStatus(ctx context.Context, d *schema.ResourceData, meta interface{}, implData resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, int, error) {
	_ = implData.(*workspaceDriftImplData)
	client, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	result, response, err := client.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(
		ctx, client.AccountId,
		d.Get("org_id").(string), d.Get("project_id").(string),
		d.Get("workspace_id").(string), d.Get("provisioner_type").(string),
	)
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err != nil {
		statusCode := 0
		if response != nil {
			statusCode = response.StatusCode
		}
		if statusCode == http.StatusNotFound {
			return workspaceDriftState{Enabled: false}, statusCode, nil
		}
		err = unmarshalIacmErrMsg(err)
		log.Printf("[ERROR] readWorkspaceDriftImpl: %v", err)
		return nil, statusCode, err
	}
	return workspaceDriftState{
		Enabled:      result.Enabled,
		PipelineID:   result.PipelineId,
		RunEvery:     result.RunEvery,
		RunEveryUnit: result.RunEveryUnit,
		StartTime:    driftStartTimeForUnit(result.RunEveryUnit, result.StartTime),
		TriggerID:    result.TriggerId,
	}, http.StatusOK, nil
}

// The managed resource represents enabled workspace drift automation,
// not the workspace itself or the underlying configuration record.
// A successful observation of Enabled=false represents resource absence.
func workspaceDriftHandleNotFoundImpl(observed resourcebuilder.ResourceState) bool {
	s, ok := observed.(workspaceDriftState)
	return ok && !s.Enabled
}

func compareWorkspaceDriftCreateStateImpl(expected, actual resourcebuilder.ResourceState) (bool, error) {
	want, ok := expected.(workspaceDriftState)
	if !ok {
		return false, fmt.Errorf("unexpected desired state %T", expected)
	}
	got, ok := actual.(workspaceDriftState)
	if !ok {
		return false, fmt.Errorf("unexpected observed state %T", actual)
	}
	return got.Enabled &&
		got.PipelineID == want.PipelineID &&
		got.RunEvery == want.RunEvery &&
		got.RunEveryUnit == want.RunEveryUnit &&
		(want.StartTime == "" || got.StartTime == want.StartTime), nil
}

func compareWorkspaceDriftUpdateStateImpl(expected, actual resourcebuilder.ResourceState) (bool, error) {
	return compareWorkspaceDriftCreateStateImpl(expected, actual)
}

func compareWorkspaceDriftDeleteStateImpl(expected, actual resourcebuilder.ResourceState) (bool, error) {
	want, ok := expected.(workspaceDriftState)
	if !ok {
		return false, fmt.Errorf("unexpected desired state %T", expected)
	}
	got, ok := actual.(workspaceDriftState)
	if !ok {
		return false, fmt.Errorf("unexpected observed state %T", actual)
	}
	return got.Enabled == want.Enabled, nil
}

func getWorkspaceDriftIDImpl(d *schema.ResourceData) (string, error) {
	fields := []string{"org_id", "project_id", "workspace_id", "provisioner_type"}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		value, ok := d.Get(field).(string)
		if !ok || strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("%s must be a nonempty string", field)
		}
		if strings.Contains(value, "/") {
			return "", fmt.Errorf("%s must not contain '/'", field)
		}
		parts = append(parts, value)
	}
	return strings.Join(parts, "/"), nil
}
