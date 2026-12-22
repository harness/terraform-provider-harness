package ansible_playbook

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// IAC-8160: the published spec typed playbook tags as a string, so the provider
// used to marshal its tag set into a JSON map string. The API speaks an array.
func TestBuildCreatePlaybook_TagsSentAsArray(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{
		"identifier":      "pb",
		"name":            "pb",
		"repository_path": "playbooks/site.yml",
		"tags":            []interface{}{"env:prod", "team:iacm"},
	})

	req := buildCreatePlaybook(d)

	assert.ElementsMatch(t, []string{"env:prod", "team:iacm"}, req.Tags)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"tags":[`)
}

func TestBuildCreatePlaybook_NoTagsAreOmitted(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{
		"identifier":      "pb",
		"name":            "pb",
		"repository_path": "playbooks/site.yml",
	})

	body, err := json.Marshal(buildCreatePlaybook(d))
	require.NoError(t, err)
	assert.NotContains(t, string(body), `"tags"`)
}

// Update is a PUT and the service writes tags unconditionally, so clearing every
// tag has to reach the API as an empty array. d.GetOk would report the empty set
// as unset and the tags would never be removed.
func TestBuildUpdatePlaybook_ClearedTagsSentAsEmptyArray(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{
		"identifier":      "pb",
		"name":            "pb",
		"repository_path": "playbooks/site.yml",
		"tags":            []interface{}{},
	})

	req := buildUpdatePlaybook(d)

	require.NotNil(t, req.Tags)
	assert.Empty(t, req.Tags)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"tags":[]`)
}

func TestReadPlaybook_TagsSetFromResponse(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{})

	diags := readPlaybook(d, &nextgen.ShowPlaybookResponse{
		Identifier: "pb",
		Name:       "pb",
		Tags:       []string{"env:prod", "team:iacm"},
	})

	require.Nil(t, diags)
	assert.ElementsMatch(t,
		[]interface{}{"env:prod", "team:iacm"},
		d.Get("tags").(*schema.Set).List(),
	)
}

// Read used to be gated on a non-empty tag string, which left tags removed
// outside Terraform orphaned in state.
func TestReadPlaybook_RemovedTagsAreClearedFromState(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{
		"identifier":      "pb",
		"name":            "pb",
		"repository_path": "playbooks/site.yml",
		"tags":            []interface{}{"env:prod"},
	})
	require.Equal(t, 1, d.Get("tags").(*schema.Set).Len())

	diags := readPlaybook(d, &nextgen.ShowPlaybookResponse{
		Identifier: "pb",
		Name:       "pb",
		Tags:       nil,
	})

	require.Nil(t, diags)
	assert.Equal(t, 0, d.Get("tags").(*schema.Set).Len())
}

// IAC-11542: the SDK typed playbook vars/env_vars as strings while the API sends
// objects, so every refresh read them back empty and the next plan re-added them.
func TestReadPlaybook_VarsSetFromResponse(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{})

	diags := readPlaybook(d, &nextgen.ShowPlaybookResponse{
		Identifier: "pb",
		Name:       "pb",
		Vars: map[string]nextgen.AnsibleVariable{
			"app_port": {Key: "app_port", Value: "8080", ValueType: "string"},
		},
		EnvVars: map[string]nextgen.AnsibleVariable{
			"APP_ENV":   {Key: "APP_ENV", Value: "dev", ValueType: "string"},
			"API_TOKEN": {Key: "API_TOKEN", Value: "api_token", ValueType: "secret"},
		},
	})

	require.Nil(t, diags)
	assert.ElementsMatch(t, []interface{}{
		map[string]interface{}{"key": "app_port", "value": "8080", "value_type": "string", "file_name": ""},
	}, d.Get("vars").(*schema.Set).List())
	assert.ElementsMatch(t, []interface{}{
		map[string]interface{}{"key": "APP_ENV", "value": "dev", "value_type": "string", "file_name": ""},
		map[string]interface{}{"key": "API_TOKEN", "value": "api_token", "value_type": "secret", "file_name": ""},
	}, d.Get("env_vars").(*schema.Set).List())
}

func TestReadPlaybook_RemovedVarsAreClearedFromState(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{
		"identifier":      "pb",
		"name":            "pb",
		"repository_path": "playbooks/site.yml",
		"vars": []interface{}{
			map[string]interface{}{"key": "app_port", "value": "8080", "value_type": "string"},
		},
		"env_vars": []interface{}{
			map[string]interface{}{"key": "APP_ENV", "value": "dev", "value_type": "string"},
		},
	})
	require.Equal(t, 1, d.Get("vars").(*schema.Set).Len())
	require.Equal(t, 1, d.Get("env_vars").(*schema.Set).Len())

	diags := readPlaybook(d, &nextgen.ShowPlaybookResponse{Identifier: "pb", Name: "pb"})

	require.Nil(t, diags)
	assert.Equal(t, 0, d.Get("vars").(*schema.Set).Len())
	assert.Equal(t, 0, d.Get("env_vars").(*schema.Set).Len())
}

// Decodes a server-shaped body through the real SDK client: the original failure
// was a decode error that the client dropped on a 200, which a hand-built
// ShowPlaybookResponse cannot reproduce.
func TestReadPlaybook_VarsSurviveClientDecode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"identifier": "pb",
			"name": "pb",
			"repository_path": "playbooks/site.yml",
			"vars": {"app_port": {"key": "app_port", "uuid": "u-1", "value": "8080", "file_name": null, "value_type": "string"}},
			"env_vars": {"API_TOKEN": {"key": "API_TOKEN", "uuid": "u-2", "value": "api_token", "file_name": null, "value_type": "secret"}}
		}`))
	}))
	defer server.Close()

	cfg := nextgen.NewConfiguration()
	cfg.BasePath = server.URL
	resp, _, err := nextgen.NewAPIClient(cfg).AnsibleApi.AnsibleShowPlaybook(context.Background(), "org", "proj", "pb", "acc")
	require.NoError(t, err)

	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{})
	require.Nil(t, readPlaybook(d, &resp))

	assert.Equal(t, 1, d.Get("vars").(*schema.Set).Len())
	assert.Equal(t, 1, d.Get("env_vars").(*schema.Set).Len())
}
