package ansible_playbook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/service/platform/config_variable_set"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type attachmentCall struct {
	method, path string
	body         string
}

// attachmentServer answers GETs with the attachments out of priority order
// and records every request.
func attachmentServer(t *testing.T) (*nextgen.APIClient, *[]attachmentCall) {
	t.Helper()
	var calls []attachmentCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, attachmentCall{method: r.Method, path: r.URL.Path, body: string(raw)})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"variable_sets": [
			{"identifier": "web_defaults", "priority": 1, "variable_set": "web_defaults"},
			{"identifier": "base", "priority": 0, "variable_set": "account.base"}
		]}`))
	}))
	t.Cleanup(server.Close)

	httpClient := retryablehttp.NewClient()
	httpClient.RetryMax = 0
	httpClient.Logger = nil
	c := nextgen.NewAPIClient(&nextgen.Configuration{
		BasePath:      server.URL,
		DefaultHeader: map[string]string{},
		HTTPClient:    httpClient,
	})
	c.AccountId = "acc"
	return c, &calls
}

func TestPlaybookAttachments(t *testing.T) {
	c, calls := attachmentServer(t)
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, baseConfig(nil))
	api := playbookAttachments(c, d)

	_, err := api.Update(context.Background(), []string{"account.base", "web_defaults"})
	require.NoError(t, err)

	refs, _, err := api.Show(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"account.base", "web_defaults"}, refs, "refs must come back in priority order")

	require.Len(t, *calls, 2)
	assert.Equal(t, http.MethodPut, (*calls)[0].method)
	assert.Equal(t, "/iacm/api/orgs/org/projects/proj/ansible/playbook/pb/configuration-variable-sets", (*calls)[0].path)
	assert.JSONEq(t, `{"variable_sets":["account.base","web_defaults"]}`, (*calls)[0].body)
	assert.Equal(t, http.MethodGet, (*calls)[1].method)
	assert.Equal(t, (*calls)[0].path, (*calls)[1].path)
}

func stateWithAttachments(t *testing.T, refs ...string) *schema.ResourceData {
	t.Helper()
	d := schema.TestResourceDataRaw(t, ResourceAnsiblePlaybook().Schema, map[string]interface{}{})
	require.Nil(t, readPlaybook(d, serverPlaybook(nil)))
	require.NoError(t, d.Set(config_variable_set.AttachmentsKey, refs))
	return d
}

func TestVariableSets_NotConfigured_PlansNothing(t *testing.T) {
	r := ResourceAnsiblePlaybook()
	diff, err := r.SimpleDiff(context.Background(), refreshedState(t, serverPlaybook(nil)), terraform.NewResourceConfigRaw(baseConfig(nil)), nil)
	require.NoError(t, err)
	assert.True(t, diff == nil || diff.Empty(), "unexpected diff: %v", diff)
}

func TestVariableSets_Reordered_SendsNewOrder(t *testing.T) {
	c, calls := attachmentServer(t)
	cfg := baseConfig(nil)
	cfg[config_variable_set.AttachmentsKey] = []interface{}{"web_defaults", "account.base"}

	_, captured := planAndCaptureUpdate(t, stateWithAttachments(t, "account.base", "web_defaults").State(), cfg)
	require.Nil(t, config_variable_set.UpdateAttachments(context.Background(), captured, playbookAttachments(c, captured)))

	require.Len(t, *calls, 1)
	assert.JSONEq(t, `{"variable_sets":["web_defaults","account.base"]}`, (*calls)[0].body)
}

func TestVariableSets_RemovedFromConfig_DetachesAll(t *testing.T) {
	c, calls := attachmentServer(t)

	_, captured := planAndCaptureUpdate(t, stateWithAttachments(t, "account.base").State(), baseConfig(nil))
	require.Nil(t, config_variable_set.UpdateAttachments(context.Background(), captured, playbookAttachments(c, captured)))

	require.Len(t, *calls, 1)
	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte((*calls)[0].body), &body))
	assert.JSONEq(t, `[]`, string(body["variable_sets"]))
}
