package iacm

import (
	"context"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceDriftStartTimeValidation(t *testing.T) {
	validate := workspaceDriftSchema()["start_time"].ValidateFunc

	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "valid time", value: "06:00"},
		{name: "hour out of range", value: "24:00", wantError: true},
		{name: "minute out of range", value: "06:60", wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := validate(tt.value, "start_time")
			if tt.wantError {
				require.NotEmpty(t, errs)
				return
			}
			require.Empty(t, errs)
		})
	}
}

func TestWorkspaceDriftRequestBody(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]interface{}
		expected nextgen.IacmWorkspaceDriftConfigRequestBody
	}{
		{
			name: "days schedule sends the start time",
			input: map[string]interface{}{
				"run_every_unit": "days", "start_time": "06:00",
			},
			expected: nextgen.IacmWorkspaceDriftConfigRequestBody{
				PipelineId: "drift", Provisioner: "opentofu", RunEvery: 1, RunEveryUnit: "days", StartTime: "06:00",
			},
		},
		{
			name:  "days schedule without a start time leaves the backend default",
			input: map[string]interface{}{"run_every_unit": "days"},
			expected: nextgen.IacmWorkspaceDriftConfigRequestBody{
				PipelineId: "drift", Provisioner: "opentofu", RunEvery: 1, RunEveryUnit: "days",
			},
		},
		{
			name: "unit casing from the configuration is accepted",
			input: map[string]interface{}{
				"run_every_unit": "Days", "start_time": "06:00",
			},
			expected: nextgen.IacmWorkspaceDriftConfigRequestBody{
				PipelineId: "drift", Provisioner: "opentofu", RunEvery: 1, RunEveryUnit: "Days", StartTime: "06:00",
			},
		},
		{
			name: "hours schedule never sends a start time carried over from state",
			input: map[string]interface{}{
				"run_every_unit": "hours", "start_time": "06:00",
			},
			expected: nextgen.IacmWorkspaceDriftConfigRequestBody{
				PipelineId: "drift", Provisioner: "opentofu", RunEvery: 1, RunEveryUnit: "hours",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := map[string]interface{}{
				"org_id":           "org",
				"project_id":       "project",
				"workspace_id":     "workspace",
				"provisioner_type": "opentofu",
				"pipeline_id":      "drift",
				"run_every":        1,
			}
			for key, value := range tt.input {
				raw[key] = value
			}
			d := schema.TestResourceDataRaw(t, workspaceDriftSchema(), raw)
			require.Equal(t, tt.expected, workspaceDriftRequestBody(d))
		})
	}
}

func TestDriftStartTimeForUnit(t *testing.T) {
	tests := []struct {
		name      string
		unit      string
		startTime string
		expected  string
	}{
		{name: "days keeps the start time", unit: "days", startTime: "06:00", expected: "06:00"},
		{name: "24 hours reads back as midnight but carries none", unit: "hours", startTime: "00:00", expected: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expected, driftStartTimeForUnit(tt.unit, tt.startTime))
		})
	}
}

func TestCompareWorkspaceDriftStateStartTime(t *testing.T) {
	base := workspaceDriftState{Enabled: true, PipelineID: "drift", RunEvery: 1, RunEveryUnit: "days"}
	with := func(startTime string) workspaceDriftState {
		s := base
		s.StartTime = startTime
		return s
	}

	tests := []struct {
		name     string
		want     workspaceDriftState
		got      workspaceDriftState
		expected bool
	}{
		{name: "no desired start time accepts any observed value", want: with(""), got: with("00:00"), expected: true},
		{name: "matching start time", want: with("06:00"), got: with("06:00"), expected: true},
		{name: "backend has not applied the start time yet", want: with("06:00"), got: with("00:00"), expected: false},
		{name: "backend does not report a start time", want: with("06:00"), got: with(""), expected: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := compareWorkspaceDriftCreateStateImpl(tt.want, tt.got)
			require.NoError(t, err)
			require.Equal(t, tt.expected, actual)
		})
	}
}

func TestWorkspaceDriftCustomizeDiffStartTime(t *testing.T) {
	resource := ResourceIacmWorkspaceDriftConfig()
	configSchema := resource.CoreConfigSchema()

	tests := []struct {
		name      string
		unit      string
		startTime *string
		wantError bool
	}{
		{name: "days schedule with a start time", unit: "days", startTime: strPtr("06:00")},
		{name: "hours schedule without a start time", unit: "hours"},
		{name: "start time is rejected for an hours schedule", unit: "hours", startTime: strPtr("06:00"), wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]cty.Value{}
			for name, attribute := range configSchema.Attributes {
				values[name] = cty.NullVal(attribute.Type)
			}
			values["org_id"] = cty.StringVal("org")
			values["project_id"] = cty.StringVal("project")
			values["workspace_id"] = cty.StringVal("workspace")
			values["provisioner_type"] = cty.StringVal("opentofu")
			values["pipeline_id"] = cty.StringVal("drift")
			values["run_every"] = cty.NumberIntVal(1)
			values["run_every_unit"] = cty.StringVal(tt.unit)
			if tt.startTime != nil {
				values["start_time"] = cty.StringVal(*tt.startTime)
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

func strPtr(s string) *string { return &s }
