package workspace

import (
	"context"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestDriftDetectionSchemaIsValid(t *testing.T) {
	require.NoError(t, ResourceWorkspace().InternalValidate(nil, true))
}

func TestDriftDetectionStartTimeValidation(t *testing.T) {
	startTime := driftDetectionSchema().Elem.(*schema.Resource).Schema["start_time"]
	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "valid time", value: "06:00"},
		{name: "hour out of range", value: "24:00", wantError: true},
		{name: "missing leading zero", value: "6:00", wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := startTime.ValidateFunc(tt.value, "start_time")
			require.Equal(t, tt.wantError, len(errs) > 0)
		})
	}
}

func TestDriftDetectionRequestBody(t *testing.T) {
	block := func(unit, startTime string) map[string]interface{} {
		return map[string]interface{}{
			"pipeline_id":    "drift",
			"run_every":      1,
			"run_every_unit": unit,
			"start_time":     startTime,
		}
	}
	want := func(unit, startTime string) nextgen.IacmWorkspaceDriftConfigRequestBody {
		return nextgen.IacmWorkspaceDriftConfigRequestBody{
			PipelineId:   "drift",
			Provisioner:  "opentofu",
			RunEvery:     1,
			RunEveryUnit: unit,
			StartTime:    startTime,
		}
	}

	tests := []struct {
		name  string
		block map[string]interface{}
		want  nextgen.IacmWorkspaceDriftConfigRequestBody
	}{
		{name: "days schedule sends the start time", block: block("days", "06:30"), want: want("days", "06:30")},
		{name: "days schedule without a start time leaves it to the backend", block: block("days", ""), want: want("days", "")},
		{name: "start time left over in state is dropped for hours", block: block("hours", "06:30"), want: want("hours", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, driftDetectionRequestBody("opentofu", tt.block))
		})
	}
}

func TestDriftDetectionCustomizeDiff(t *testing.T) {
	resource := ResourceWorkspace()
	configSchema := resource.CoreConfigSchema()
	implied := configSchema.ImpliedType()

	tests := []struct {
		name      string
		block     *struct{ unit, startTime string }
		wantError bool
	}{
		{name: "no block"},
		{name: "days schedule with a start time", block: &struct{ unit, startTime string }{"days", "06:00"}},
		{name: "hours schedule without a start time", block: &struct{ unit, startTime string }{"hours", ""}},
		{name: "start time is rejected for an hours schedule", block: &struct{ unit, startTime string }{"hours", "06:00"}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]cty.Value{}
			for name, attributeType := range implied.AttributeTypes() {
				values[name] = cty.NullVal(attributeType)
			}
			values["identifier"] = cty.StringVal("ws")
			values["name"] = cty.StringVal("ws")
			values["org_id"] = cty.StringVal("org")
			values["project_id"] = cty.StringVal("project")
			values["provisioner_type"] = cty.StringVal("opentofu")

			blockType := implied.AttributeType("drift_detection").ElementType()
			values["drift_detection"] = cty.ListValEmpty(blockType)
			if tt.block != nil {
				block := map[string]cty.Value{}
				for name, attributeType := range blockType.AttributeTypes() {
					block[name] = cty.NullVal(attributeType)
				}
				block["enabled"] = cty.True
				block["pipeline_id"] = cty.StringVal("drift")
				block["run_every"] = cty.NumberIntVal(1)
				block["run_every_unit"] = cty.StringVal(tt.block.unit)
				if tt.block.startTime != "" {
					block["start_time"] = cty.StringVal(tt.block.startTime)
				}
				values["drift_detection"] = cty.ListVal([]cty.Value{cty.ObjectVal(block)})
			}

			rawConfig := cty.ObjectVal(values)
			config := terraform.NewResourceConfigShimmed(rawConfig, configSchema)
			// Terraform hands the SDK the raw configuration through the prior state.
			_, err := resource.Diff(context.Background(), &terraform.InstanceState{RawConfig: rawConfig}, config, nil)

			if tt.wantError {
				require.ErrorContains(t, err, "start_time is only supported")
				return
			}
			require.NoError(t, err)
		})
	}
}
