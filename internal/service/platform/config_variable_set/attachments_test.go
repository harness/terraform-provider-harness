package config_variable_set

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const featureDisabledBody = `{"message":"configuration variable sets are not enabled for account=acc"}`

func ownerSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"identifier":   {Type: schema.TypeString, Required: true},
		AttachmentsKey: AttachmentsSchema(false, "inventory"),
	}
}

func ownerData(t *testing.T, refs []interface{}) *schema.ResourceData {
	t.Helper()
	cfg := map[string]interface{}{"identifier": "inv"}
	if refs != nil {
		cfg[AttachmentsKey] = refs
	}
	d := schema.TestResourceDataRaw(t, ownerSchema(), cfg)
	d.SetId("inv")
	return d
}

type fakeAPI struct {
	shown   []string
	updated [][]string
	showErr bool
}

func (f *fakeAPI) api(t *testing.T) AttachmentAPI {
	return AttachmentAPI{
		Show: func(ctx context.Context) ([]string, *http.Response, error) {
			if f.showErr {
				return erroringShow(t, http.StatusNotFound, featureDisabledBody)
			}
			return f.shown, nil, nil
		},
		Update: func(ctx context.Context, refs []string) (*http.Response, error) {
			f.updated = append(f.updated, refs)
			return nil, nil
		},
	}
}

// erroringShow makes a real SDK call against a server returning status, so
// the error has the same type and body the provider sees in production.
func erroringShow(t *testing.T, status int, body string) ([]string, *http.Response, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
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
	_, httpResp, err := c.AnsibleApi.AnsibleShowInventoryConfigurationVariableSets(context.Background(), "org", "proj", "inv", "acc")
	require.Error(t, err)
	return nil, httpResp, err
}

func TestAttachmentsSchemaIsOptionalNotComputed(t *testing.T) {
	s := AttachmentsSchema(false, "inventory")
	assert.True(t, s.Optional)
	assert.False(t, s.Computed, "a Computed list would hide detaching by removing the attribute")
	assert.Equal(t, schema.TypeList, s.Type, "order is priority, so this must be a list")
}

func TestReadAttachments_NotConfigured_DoesNotCallTheAPI(t *testing.T) {
	f := &fakeAPI{showErr: true}
	d := ownerData(t, nil)

	require.Nil(t, ReadAttachments(context.Background(), d, f.api(t)))
	assert.Empty(t, d.Get(AttachmentsKey))
}

func TestReadAttachments_Configured_RefreshesFromServer(t *testing.T) {
	f := &fakeAPI{shown: []string{"account.base", "web_defaults", "org.added_in_ui"}}
	d := ownerData(t, []interface{}{"account.base", "web_defaults"})

	require.Nil(t, ReadAttachments(context.Background(), d, f.api(t)))
	assert.Equal(t, []interface{}{"account.base", "web_defaults", "org.added_in_ui"}, d.Get(AttachmentsKey))
}

// With the flag off the attachment API returns 404. The owner was just read,
// so the 404 must surface as an error instead of dropping the owner from state.
func TestReadAttachments_FeatureDisabled_IsAnErrorAndKeepsTheOwner(t *testing.T) {
	f := &fakeAPI{showErr: true}
	d := ownerData(t, []interface{}{"web_defaults"})

	diags := ReadAttachments(context.Background(), d, f.api(t))
	require.True(t, diags.HasError())
	assert.Contains(t, diags[0].Summary, "configuration variable sets are not enabled")
	assert.Equal(t, "inv", d.Id())
}

func TestReadAttachmentsForDataSource_FeatureDisabled_ReportsNone(t *testing.T) {
	f := &fakeAPI{showErr: true}
	d := schema.TestResourceDataRaw(t, map[string]*schema.Schema{AttachmentsKey: AttachmentsSchema(true, "inventory")}, map[string]interface{}{})
	d.SetId("inv")

	require.Nil(t, ReadAttachmentsForDataSource(context.Background(), d, f.api(t)))
	assert.Empty(t, d.Get(AttachmentsKey))
}

func TestCreateAttachments(t *testing.T) {
	f := &fakeAPI{}
	require.Nil(t, CreateAttachments(context.Background(), ownerData(t, nil), f.api(t)))
	assert.Empty(t, f.updated, "nothing to attach, so no call")

	require.Nil(t, CreateAttachments(context.Background(), ownerData(t, []interface{}{"account.base", "web_defaults"}), f.api(t)))
	assert.Equal(t, [][]string{{"account.base", "web_defaults"}}, f.updated)
}

func TestIsFeatureDisabled(t *testing.T) {
	_, _, err := erroringShow(t, http.StatusNotFound, featureDisabledBody)
	assert.True(t, isFeatureDisabled(err))

	_, _, err = erroringShow(t, http.StatusNotFound, `{"message":"inventory not found"}`)
	assert.False(t, isFeatureDisabled(err))
}
