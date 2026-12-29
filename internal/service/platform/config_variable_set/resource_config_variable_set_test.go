package config_variable_set

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchemasAreValid(t *testing.T) {
	require.NoError(t, ResourceConfigVariableSet().InternalValidate(nil, true))
	require.NoError(t, DataSourceConfigVariableSet().InternalValidate(nil, false))
	assert.NotContains(t, ResourceConfigVariableSet().Schema, "tags", "the API has no tags")
}

func setConfig() map[string]interface{} {
	return map[string]interface{}{
		"identifier": "web_defaults",
		"name":       "Web defaults",
		"org_id":     "org",
		"project_id": "proj",
		"environment_variable": []interface{}{
			map[string]interface{}{"key": "ANSIBLE_HOST_KEY_CHECKING", "value": "false", "value_type": "string"},
		},
		"ansible_variable": []interface{}{
			map[string]interface{}{"key": "http_port", "value": "8080", "value_type": "number"},
			map[string]interface{}{"key": "db_password", "value": "account.db_pass", "value_type": "secret"},
		},
	}
}

func serverSet() *nextgen.ConfigurationVariableSetsGetConfigurationVariableSetAccountLevelResponseBody {
	return &nextgen.ConfigurationVariableSetsGetConfigurationVariableSetAccountLevelResponseBody{
		Account:    "acc",
		Org:        "org",
		Project:    "proj",
		Identifier: "web_defaults",
		Name:       "Web defaults",
		Type_:      "ansible",
		EnvironmentVariables: map[string]nextgen.ConfigurationVariableSetVar{
			"ANSIBLE_HOST_KEY_CHECKING": {Key: "ANSIBLE_HOST_KEY_CHECKING", Value: "false", ValueType: "string"},
		},
		Variables: map[string]nextgen.ConfigurationVariableSetVar{
			"http_port":   {Key: "http_port", Value: "8080", ValueType: "number"},
			"db_password": {Key: "db_password", Value: "account.db_pass", ValueType: "secret"},
		},
	}
}

func TestBuildCreateRequest(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceConfigVariableSet().Schema, setConfig())

	req, err := buildCreateRequest(d)
	require.NoError(t, err)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"identifier": "web_defaults",
		"name": "Web defaults",
		"type": "ansible",
		"environment_variables": {
			"ANSIBLE_HOST_KEY_CHECKING": {"key": "ANSIBLE_HOST_KEY_CHECKING", "value": "false", "value_type": "string"}
		},
		"variables": {
			"http_port": {"key": "http_port", "value": "8080", "value_type": "number"},
			"db_password": {"key": "db_password", "value": "account.db_pass", "value_type": "secret"}
		}
	}`, string(body))
}

func TestBuildCreateRequest_DuplicateKeyIsRejected(t *testing.T) {
	cfg := setConfig()
	cfg["ansible_variable"] = []interface{}{
		map[string]interface{}{"key": "http_port", "value": "8080", "value_type": "number"},
		map[string]interface{}{"key": "http_port", "value": "9090", "value_type": "number"},
	}
	d := schema.TestResourceDataRaw(t, ResourceConfigVariableSet().Schema, cfg)

	_, err := buildCreateRequest(d)
	assert.ErrorContains(t, err, `ansible_variable key "http_port" is set more than once`)
}

// The server replaces every variable on update, so removing all blocks must
// send no maps, which clears them.
func TestBuildUpdateRequest_RemovedVariablesAreCleared(t *testing.T) {
	cfg := setConfig()
	delete(cfg, "environment_variable")
	delete(cfg, "ansible_variable")
	d := schema.TestResourceDataRaw(t, ResourceConfigVariableSet().Schema, cfg)

	req, err := buildUpdateRequest(d)
	require.NoError(t, err)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.JSONEq(t, `{"name": "Web defaults"}`, string(body))
}

func TestReadConfigVariableSet(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceConfigVariableSet().Schema, map[string]interface{}{})
	readConfigVariableSet(d, serverSet())

	assert.Equal(t, "web_defaults", d.Id())
	assert.Equal(t, "ansible", d.Get("type"))
	assert.Equal(t, "proj", d.Get("project_id"))
	assert.Equal(t, 1, d.Get("environment_variable").(*schema.Set).Len())
	assert.Equal(t, 2, d.Get("ansible_variable").(*schema.Set).Len())
}

func TestServerMatchesConfig_PlansNothing(t *testing.T) {
	r := ResourceConfigVariableSet()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
	readConfigVariableSet(d, serverSet())

	diff, err := r.SimpleDiff(context.Background(), d.State(), terraform.NewResourceConfigRaw(setConfig()), nil)
	require.NoError(t, err)
	assert.True(t, diff == nil || diff.Empty(), "unexpected diff: %v", diff)
}

func TestScopeChangeReplacesTheSet(t *testing.T) {
	r := ResourceConfigVariableSet()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
	readConfigVariableSet(d, serverSet())

	cfg := setConfig()
	delete(cfg, "project_id")
	diff, err := r.SimpleDiff(context.Background(), d.State(), terraform.NewResourceConfigRaw(cfg), nil)
	require.NoError(t, err)
	require.NotNil(t, diff)
	assert.True(t, diff.RequiresNew())
}

func TestGetScope(t *testing.T) {
	cases := map[string]struct {
		cfg  map[string]interface{}
		want scopeLevel
	}{
		"account": {map[string]interface{}{}, scopeAccount},
		"org":     {map[string]interface{}{"org_id": "org"}, scopeOrg},
		"project": {map[string]interface{}{"org_id": "org", "project_id": "proj"}, scopeProject},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, ResourceConfigVariableSet().Schema, tc.cfg)
			assert.Equal(t, tc.want, getScope(d).level)
		})
	}
}

func TestVariableValidation(t *testing.T) {
	r := ResourceConfigVariableSet()
	cfg := setConfig()
	cfg["ansible_variable"] = []interface{}{
		map[string]interface{}{"key": "1bad-key", "value": "x", "value_type": "string"},
		map[string]interface{}{"key": "ok", "value": "x", "value_type": "list"},
	}
	diags := r.Validate(terraform.NewResourceConfigRaw(cfg))
	require.True(t, diags.HasError())

	var msgs []string
	for _, d := range diags {
		msgs = append(msgs, d.Summary+": "+d.Detail)
	}
	assert.Len(t, msgs, 2, "%v", msgs)
}
