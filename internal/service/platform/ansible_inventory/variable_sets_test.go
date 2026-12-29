package ansible_inventory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/service/platform/config_variable_set"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInventoryAttachments(t *testing.T) {
	c, calls := recordingClient(t)
	c.AccountId = "acc"
	d := schema.TestResourceDataRaw(t, ResourceAnsibleInventory().Schema, baseConfig(nil))

	_, err := inventoryAttachments(c, d).Update(context.Background(), []string{"org.team_vars", "web_defaults"})
	require.NoError(t, err)

	got := calls()
	require.Len(t, got, 1)
	assert.Equal(t, http.MethodPut, got[0].method)
	assert.Equal(t, "/iacm/api/orgs/"+d.Get("org_id").(string)+"/projects/"+d.Get("project_id").(string)+
		"/ansible/inventory/"+d.Get("identifier").(string)+"/configuration-variable-sets", got[0].path)
	assert.JSONEq(t, `["org.team_vars","web_defaults"]`, string(got[0].body["variable_sets"]))
}

func TestInventoryAttachments_ShowSortsByPriority(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"variable_sets": [
			{"priority": 2, "variable_set": "web_defaults"},
			{"priority": 0, "variable_set": "account.base"},
			{"priority": 1, "variable_set": "org.team_vars"}
		]}`))
	}))
	t.Cleanup(server.Close)
	httpClient := retryablehttp.NewClient()
	httpClient.RetryMax = 0
	httpClient.Logger = nil
	c := nextgen.NewAPIClient(&nextgen.Configuration{BasePath: server.URL, DefaultHeader: map[string]string{}, HTTPClient: httpClient})
	c.AccountId = "acc"
	d := schema.TestResourceDataRaw(t, ResourceAnsibleInventory().Schema, baseConfig(nil))

	refs, _, err := inventoryAttachments(c, d).Show(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"account.base", "org.team_vars", "web_defaults"}, refs)
}

func TestVariableSetsSchemas(t *testing.T) {
	assert.False(t, ResourceAnsibleInventory().Schema[config_variable_set.AttachmentsKey].Computed)
	assert.True(t, DataSourceAnsibleInventory().Schema[config_variable_set.AttachmentsKey].Computed)
}
