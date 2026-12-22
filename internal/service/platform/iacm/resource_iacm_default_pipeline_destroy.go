package iacm

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var destroyIdentityFields = []string{"org_id", "project_id", "workspace_id", "provisioner_type"}

func destroySettingsSchema(dataSource bool) map[string]*schema.Schema {
	fields := map[string]*schema.Schema{}
	for _, name := range destroyIdentityFields {
		fields[name] = &schema.Schema{Type: schema.TypeString, Required: true, ForceNew: !dataSource, ValidateFunc: validation.StringIsNotWhiteSpace}
	}
	fields["org_id"].Description = "Organization identifier."
	fields["project_id"].Description = "Project identifier."
	fields["workspace_id"].Description = "Workspace identifier."
	fields["provisioner_type"].Description = "Provisioner for the destroy pipeline, such as terraform or opentofu."
	field := func(name string, kind schema.ValueType, description string) {
		fields[name] = &schema.Schema{Type: kind, Description: description, Optional: !dataSource, Computed: dataSource}
	}
	field("pipeline_id", schema.TypeString, "Identifier of the effective destroy pipeline.")
	field("delete_workspace", schema.TypeBool, "Whether to delete the workspace after successful infrastructure destruction.")
	field("destroy_delay_value", schema.TypeInt, "Positive number of units before destroying infrastructure.")
	field("destroy_delay_unit", schema.TypeString, "Unit for the destruction delay (seconds, minutes, hours or days).")
	field("destroy_on_date", schema.TypeString, "Fixed destruction date in YYYY-MM-DD format, as an alternative to a delay.")
	field("delete_delay_value", schema.TypeInt, "Positive number of units after destruction before deleting the workspace.")
	field("delete_delay_unit", schema.TypeString, "Unit for the workspace deletion delay (seconds, minutes, hours or days).")
	field("delete_on_date", schema.TypeString, "Fixed workspace deletion date in YYYY-MM-DD format. Must follow the destruction date when both use dates.")
	if dataSource {
		field("enabled", schema.TypeBool, "Whether destruction is scheduled for this workspace.")
		field("source", schema.TypeString, "Origin of the schedule (workspace, project or disabled). Empty if no configuration exists.")
		return fields
	}
	fields["enable"] = &schema.Schema{Type: schema.TypeBool, Required: true, Description: "Enable scheduled destruction. Set false to opt the workspace out, including inherited schedules."}
	fields["pipeline_id"].Description += " Required when enabled. Assign the pipeline separately on the workspace or project."
	fields["pipeline_id"].ValidateFunc = validation.StringIsNotWhiteSpace
	fields["delete_workspace"].Default = false
	for _, action := range []string{"destroy", "delete"} {
		fields[action+"_delay_value"].ValidateFunc = validation.IntBetween(1, math.MaxInt32)
		fields[action+"_delay_unit"].ValidateFunc = validation.StringInSlice([]string{"seconds", "minutes", "hours", "days"}, false)
	}
	return fields
}

func destroySettingsID(d *schema.ResourceData) (string, error) {
	parts := make([]string, len(destroyIdentityFields))
	for i, key := range destroyIdentityFields {
		v := d.Get(key).(string)
		if strings.TrimSpace(v) == "" || strings.Contains(v, "/") {
			return "", fmt.Errorf("invalid %s in IaCM destroy settings identity", key)
		}
		parts[i] = v
	}
	return strings.Join(parts, "/"), nil
}

func importDestroySettings(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	parts := strings.Split(d.Id(), "/")
	if len(parts) != len(destroyIdentityFields) {
		return nil, fmt.Errorf("expected org_id/project_id/workspace_id/provisioner_type")
	}
	for i, key := range destroyIdentityFields {
		if err := d.Set(key, parts[i]); err != nil {
			return nil, err
		}
	}
	if _, err := destroySettingsID(d); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

type destroySettingsValues interface {
	Get(string) interface{}
	Id() string
	HasChanges(...string) bool
}

func validateDestroyDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Get("enable") != true {
		return nil
	}
	for _, field := range []string{"pipeline_id", "destroy_delay_value", "destroy_delay_unit", "destroy_on_date", "delete_workspace", "delete_delay_value", "delete_delay_unit", "delete_on_date"} {
		if !d.NewValueKnown(field) {
			return nil
		}
	}
	return validateDestroySettings(d)
}

// Recheck after Terraform resolves any values unknown at plan time.
func validateDestroySettings(d destroySettingsValues) error {
	if d.Get("enable") != true {
		return nil
	}
	if strings.TrimSpace(d.Get("pipeline_id").(string)) == "" {
		return fmt.Errorf("pipeline_id is required when enable is true")
	}
	for _, action := range []string{"destroy", "delete"} {
		value := d.Get(action + "_delay_value").(int)
		unit := d.Get(action + "_delay_unit").(string)
		date := d.Get(action + "_on_date").(string)
		if action == "delete" && d.Get("delete_workspace") != true {
			if value != 0 || unit != "" || date != "" {
				return fmt.Errorf("a deletion schedule requires delete_workspace = true")
			}
			continue
		}
		if (value > 0) != (unit != "") || (value > 0) == (date != "") {
			return fmt.Errorf("set either %s_delay_value with %s_delay_unit or %s_on_date", action, action, action)
		}
		if date != "" {
			parsed, err := time.Parse(time.DateOnly, date)
			if err != nil {
				return fmt.Errorf("%s_on_date must be a valid YYYY-MM-DD date", action)
			}
			// An unchanged date can expire between plans. Validate its age only
			// when creating, enabling or rescheduling the corresponding action.
			checkAge := d.Id() == "" || d.HasChanges("enable", action+"_on_date")
			if action == "delete" && d.HasChanges("delete_workspace") {
				checkAge = true
			}
			if checkAge && parsed.Before(time.Now().UTC().Truncate(24*time.Hour)) {
				return fmt.Errorf("%s_on_date must be today or later (UTC)", action)
			}
		}
	}
	destroy, deletion := d.Get("destroy_on_date").(string), d.Get("delete_on_date").(string)
	if destroy != "" && deletion != "" && deletion <= destroy {
		return fmt.Errorf("delete_on_date must be after destroy_on_date")
	}
	return nil
}

func ResourceIacmDefaultPipelineDestroy() *schema.Resource {
	read := resourcebuilder.ReadOpApiDefinition{
		ReadApiCallerFn: readDestroySettings,
		HandleNotFoundFn: func(state resourcebuilder.ResourceState) bool {
			s := state.(nextgen.IacmWorkspaceDestroySettingsResponse)
			// An inherited project schedule must never be adopted as a workspace override.
			return s.Source != "workspace" && s.Source != "disabled"
		},
		ApplyStateMappings: mapDestroyResource,
	}
	write := resourcebuilder.ResourceOpDefinition{
		ApiOpModel:        resourcebuilder.AsyncApiOp,
		ApiCallerFn:       writeDestroySettings,
		DesiredState:      resourcebuilder.DesiredResourceState{Source: resourcebuilder.SourceTerraformConfig, ToStateFromSourceFn: desiredDestroySettings},
		PollDefinition:    destroySettingsPoll(compareDestroySettings),
		ReadAfterConverge: read,
	}
	remove := resourcebuilder.ResourceOpDefinition{
		ApiOpModel:   resourcebuilder.AsyncApiOp,
		ApiCallerFn:  disableDestroySettings,
		DesiredState: resourcebuilder.DesiredResourceState{Source: resourcebuilder.SourceTerraformConfig, ToStateFromSourceFn: func(*schema.ResourceData) (resourcebuilder.ResourceState, error) { return false, nil }},
		PollDefinition: destroySettingsPoll(func(_, observed resourcebuilder.ResourceState) (bool, error) {
			s := observed.(nextgen.IacmWorkspaceDestroySettingsResponse)
			return !s.Enabled && (s.Source == "disabled" || s.Source == ""), nil
		}),
	}
	r, err := resourcebuilder.NewResourceProvider(resourcebuilder.ResourceProviderDefinition{
		Description: "Manage scheduled infrastructure destruction for one IaCM workspace. Assign the destroy pipeline separately using the workspace default_pipelines map or a project default. Use one delay pair or one fixed date per enabled action. Removing this resource disables automatic destruction and opts out of project inheritance. The pipeline assignment remains intact.",
		Schema:      destroySettingsSchema(false),
		Create:      resourcebuilder.CreateOpApiDefinition{ResourceOpDefinition: write, GetResourceID: destroySettingsID},
		Read:        read,
		Update:      resourcebuilder.UpdateOpApiDefinition{ResourceOpDefinition: write},
		Delete:      resourcebuilder.DeleteOpApiDefinition{ResourceOpDefinition: remove},
		Import:      resourcebuilder.ImportOpDefinition{ImporterFn: importDestroySettings},
	})
	if err != nil {
		panic(fmt.Errorf("build IaCM destroy settings resource: %w", err))
	}
	r.CustomizeDiff = validateDestroyDiff
	return r
}

func destroySettingsPoll(compare resourcebuilder.ResourceStateComparatorFn) *resourcebuilder.PollDefinition {
	// The workspace endpoint completes synchronously. Verify once and reuse that GET for state.
	strategy, err := resourcebuilder.NewFixedDelayStrategy(0, time.Second, 30*time.Second)
	if err != nil {
		panic(err)
	}
	poll, err := resourcebuilder.NewPollDefinition(resourcebuilder.PollDefinitionParams{
		Strategy:               strategy,
		MaxAttempts:            1,
		CanReturnResourceState: true,
		ResourceComparatorFn:   compare,
		PollFn: func(ctx context.Context, d *schema.ResourceData, meta interface{}, impl resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, resourcebuilder.PollErrorKind, error) {
			s, err := readDestroySettings(ctx, d, meta, impl)
			if err != nil {
				return nil, resourcebuilder.PollErrorTerminal, err
			}
			return s, resourcebuilder.PollErrorNone, nil
		},
	})
	if err != nil {
		panic(err)
	}
	return &poll
}

func destroyRequest(d *schema.ResourceData) nextgen.IacmWorkspaceDestroySettingsRequest {
	return nextgen.IacmWorkspaceDestroySettingsRequest{
		PipelineId:        d.Get("pipeline_id").(string),
		Provisioner:       d.Get("provisioner_type").(string),
		DestroyDelayValue: int32(d.Get("destroy_delay_value").(int)),
		DestroyDelayUnit:  d.Get("destroy_delay_unit").(string),
		DestroyOnDate:     d.Get("destroy_on_date").(string),
		DeleteWorkspace:   d.Get("delete_workspace").(bool),
		DeleteDelayValue:  int32(d.Get("delete_delay_value").(int)),
		DeleteDelayUnit:   d.Get("delete_delay_unit").(string),
		DeleteOnDate:      d.Get("delete_on_date").(string),
	}
}

func desiredDestroySettings(d *schema.ResourceData) (resourcebuilder.ResourceState, error) {
	if err := validateDestroySettings(d); err != nil {
		return nil, err
	}
	if !d.Get("enable").(bool) {
		return nextgen.IacmWorkspaceDestroySettingsResponse{Source: "disabled"}, nil
	}
	body := destroyRequest(d)
	return nextgen.IacmWorkspaceDestroySettingsResponse{
		Enabled:          true,
		Source:           "workspace",
		PipelineId:       body.PipelineId,
		TTLValue:         body.DestroyDelayValue,
		TTLUnit:          body.DestroyDelayUnit,
		DestroyOnDate:    body.DestroyOnDate,
		DeleteWorkspace:  body.DeleteWorkspace,
		DeleteDelayValue: body.DeleteDelayValue,
		DeleteDelayUnit:  body.DeleteDelayUnit,
		DeleteOnDate:     body.DeleteOnDate,
	}, nil
}

func compareDestroySettings(expected, observed resourcebuilder.ResourceState) (bool, error) {
	want := expected.(nextgen.IacmWorkspaceDestroySettingsResponse)
	got := observed.(nextgen.IacmWorkspaceDestroySettingsResponse)
	if got.Enabled != want.Enabled || got.Source != want.Source {
		return false, fmt.Errorf("expected enable=%t source=%q, got enable=%t source=%q", want.Enabled, want.Source, got.Enabled, got.Source)
	}
	if !want.Enabled {
		return true, nil
	}
	// The backend can omit pipeline_id if its best-effort lookup fails.
	if got.PipelineId != "" && got.PipelineId != want.PipelineId {
		return false, fmt.Errorf("expected destroy pipeline %q, got %q", want.PipelineId, got.PipelineId)
	}
	return got.TTLValue == want.TTLValue && got.TTLUnit == want.TTLUnit && got.DestroyOnDate == want.DestroyOnDate &&
		got.DeleteWorkspace == want.DeleteWorkspace && got.DeleteDelayValue == want.DeleteDelayValue && got.DeleteDelayUnit == want.DeleteDelayUnit && got.DeleteOnDate == want.DeleteOnDate, nil
}

func writeDestroySettings(ctx context.Context, d *schema.ResourceData, meta interface{}, impl resourcebuilder.ResourceProviderImplData) error {
	if _, err := destroySettingsID(d); err != nil {
		return err
	}
	if !d.Get("enable").(bool) {
		return disableDestroySettings(ctx, d, meta, impl)
	}
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	org, project, workspace, provisioner := destroyScope(d)
	// The TTL API accepts pipeline_id but runs the already assigned pipeline.
	// Check the assignment before scheduling a destructive action.
	rows, _, err := c.SettingsApi.SettingsListDefaultPipelines(ctx, org, project, c.AccountId, &nextgen.SettingsApiSettingsListDefaultPipelinesOpts{Workspace: optional.NewString(workspace)})
	if err != nil {
		return fmt.Errorf("read assigned destroy pipeline: %w", unmarshalIacmErrMsg(err))
	}
	var pipeline string
	for _, row := range rows {
		if row.Operation != "destroy" || row.Provisioner != provisioner || row.Pipeline == "" {
			continue
		}
		if row.Workspace == workspace {
			pipeline = row.Pipeline
			break
		}
		if row.Workspace == "" {
			pipeline = row.Pipeline
		}
	}
	if pipeline == "" {
		return fmt.Errorf("no destroy pipeline assigned to workspace %q or its project for %s", workspace, provisioner)
	}
	if pipeline != d.Get("pipeline_id").(string) {
		return fmt.Errorf("pipeline_id must match the assigned destroy pipeline %q for workspace %q", pipeline, workspace)
	}
	_, _, err = c.WorkspaceApi.UpsertIacmWorkspaceDestroySettings(ctx, c.AccountId, org, project, workspace, destroyRequest(d))
	return unmarshalIacmErrMsg(err)
}

func disableDestroySettings(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) error {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	org, project, workspace, provisioner := destroyScope(d)
	_, resp, err := c.WorkspaceApi.DisableIacmWorkspaceDestroySettings(ctx, c.AccountId, org, project, workspace, provisioner)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return unmarshalIacmErrMsg(err)
}

func destroyScope(d *schema.ResourceData) (org, project, workspace, provisioner string) {
	return d.Get("org_id").(string), d.Get("project_id").(string), d.Get("workspace_id").(string), d.Get("provisioner_type").(string)
}

type destroyReadOptions struct{ dataSource bool }

func readDestroySettings(ctx context.Context, d *schema.ResourceData, meta interface{}, impl resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	org, project, workspace, provisioner := destroyScope(d)
	s, resp, err := c.WorkspaceApi.GetIacmWorkspaceDestroySettings(ctx, c.AccountId, org, project, workspace, provisioner)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		if opt, ok := impl.(destroyReadOptions); ok && opt.dataSource {
			return nil, fmt.Errorf("workspace %q not found in %s/%s", workspace, org, project)
		}
		return nextgen.IacmWorkspaceDestroySettingsResponse{}, nil
	}
	if err != nil {
		return nil, unmarshalIacmErrMsg(err)
	}
	if s.Source != "" && s.Source != "disabled" && s.Source != "workspace" && s.Source != "project" {
		return nil, fmt.Errorf("unknown IaCM destroy settings source %q", s.Source)
	}
	if s.Enabled != (s.Source == "workspace" || s.Source == "project") {
		return nil, fmt.Errorf("inconsistent IaCM destroy settings: enabled=%t source=%q", s.Enabled, s.Source)
	}
	return s, nil
}

func mapDestroyResource(observed resourcebuilder.ResourceState, d *schema.ResourceData) error {
	s := observed.(nextgen.IacmWorkspaceDestroySettingsResponse)
	// A disabled workspace has no stored schedule. Preserve configured values for re-enabling.
	if !s.Enabled && !d.Get("enable").(bool) {
		return d.Set("enable", false)
	}
	if err := d.Set("enable", s.Enabled); err != nil {
		return err
	}
	if s.PipelineId == "" {
		s.PipelineId = d.Get("pipeline_id").(string)
	}
	return mapDestroySchedule(s, d)
}

func mapDestroySchedule(s nextgen.IacmWorkspaceDestroySettingsResponse, d *schema.ResourceData) error {
	for name, val := range map[string]interface{}{
		"pipeline_id":         s.PipelineId,
		"destroy_delay_value": int(s.TTLValue),
		"destroy_delay_unit":  s.TTLUnit,
		"destroy_on_date":     s.DestroyOnDate,
		"delete_workspace":    s.DeleteWorkspace,
		"delete_delay_value":  int(s.DeleteDelayValue),
		"delete_delay_unit":   s.DeleteDelayUnit,
		"delete_on_date":      s.DeleteOnDate,
	} {
		if err := d.Set(name, val); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	return nil
}
