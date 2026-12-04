package repo

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildRepoImportBodyPipelines(t *testing.T) {
	tests := []struct {
		name       string
		value      string
		configured bool
		wantSet    bool
	}{
		{name: "omitted", wantSet: false},
		{name: "empty", value: "", configured: true, wantSet: false},
		{name: "convert", value: "convert", configured: true, wantSet: true},
		{name: "ignore", value: "ignore", configured: true, wantSet: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := map[string]interface{}{
				"type": "github",
				"repo": "octocat/hello-world",
			}
			if tt.configured {
				source["pipelines"] = tt.value
			}

			d := schema.TestResourceDataRaw(t, ResourceRepo().Schema, map[string]interface{}{
				"identifier": "example",
				"source":     []interface{}{source},
			})
			body := buildRepoImportBody(d)
			payload, err := json.Marshal(body)
			require.NoError(t, err)

			if !tt.wantSet {
				assert.Nil(t, body.Pipelines)
				assert.NotContains(t, string(payload), `"pipelines"`)
				return
			}

			require.NotNil(t, body.Pipelines)
			assert.Equal(t, code.ImporterPipelineOption(tt.value), *body.Pipelines)
			assert.Contains(t, string(payload), fmt.Sprintf(`"pipelines":%q`, tt.value))
		})
	}
}

func TestResourceRepoSourcePipelinesSchema(t *testing.T) {
	resource := ResourceRepo()
	require.NoError(t, resource.InternalValidate(resource.Schema, true))

	sourceResource, ok := resource.Schema["source"].Elem.(*schema.Resource)
	require.True(t, ok)
	pipelines, ok := sourceResource.Schema["pipelines"]
	require.True(t, ok)
	assert.True(t, pipelines.Optional)
	require.NotNil(t, pipelines.ValidateFunc)

	for _, value := range []string{"convert", "ignore"} {
		t.Run("valid_"+value, func(t *testing.T) {
			warnings, errors := pipelines.ValidateFunc(value, "source.0.pipelines")
			assert.Empty(t, warnings)
			assert.Empty(t, errors)
		})
	}

	for _, value := range []string{"CONVERT", "skip"} {
		t.Run("invalid_"+value, func(t *testing.T) {
			_, errors := pipelines.ValidateFunc(value, "source.0.pipelines")
			assert.NotEmpty(t, errors)
		})
	}
}
