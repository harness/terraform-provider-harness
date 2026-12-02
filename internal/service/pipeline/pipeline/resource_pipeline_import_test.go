package pipeline

import (
	"testing"

	"github.com/antihax/optional"
	"github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestResourcePipelineImportInitializesIgnoreRuntimeInputDefaults(t *testing.T) {
	tests := []struct {
		name       string
		importID   string
		branchName string
	}{
		{
			name:     "project pipeline",
			importID: "org/project/pipeline",
		},
		{
			name:       "remote pipeline branch",
			importID:   "org/project/pipeline/feature",
			branchName: "feature",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := schema.InternalMap(ResourcePipeline().Schema).Data(&terraform.InstanceState{
				ID:         tt.importID,
				Attributes: map[string]string{"id": tt.importID},
			}, nil)
			require.NoError(t, err)

			imported, err := ResourcePipeline().Importer.State(d, nil)
			require.NoError(t, err)
			require.Len(t, imported, 1)
			require.Same(t, d, imported[0])
			require.Equal(t, "pipeline", d.Id())
			require.Equal(t, "org", d.Get("org_id"))
			require.Equal(t, "project", d.Get("project_id"))
			require.Equal(t, "pipeline", d.Get("identifier"))
			require.Equal(t, tt.branchName, d.Get("git_details.0.branch_name"))
			require.Equal(t, "false", d.State().Attributes[ignoreRuntimeInputDefaultsAttr])

			readPipeline(d, nextgen.PipelineGetResponseBody{
				Identifier:   "pipeline",
				Name:         "pipeline",
				PipelineYaml: "pipeline:\n  identifier: pipeline\n  name: pipeline\n",
			}, "org", "project", false, optional.EmptyString(), optional.EmptyString(), optional.EmptyString(), optional.EmptyString())
			require.Equal(t, "false", d.State().Attributes[ignoreRuntimeInputDefaultsAttr])
		})
	}
}

func TestReadPipelinePreservesIgnoreRuntimeInputDefaults(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			d := resourceDataWithIgnoreRuntimeInputDefaults(t, enabled)

			readPipeline(d, nextgen.PipelineGetResponseBody{
				Identifier:   "pipeline",
				Name:         "pipeline",
				PipelineYaml: "pipeline:\n  identifier: pipeline\n  name: pipeline\n",
			}, "org", "project", false, optional.EmptyString(), optional.EmptyString(), optional.EmptyString(), optional.EmptyString())

			require.Equal(t, enabled, d.Get(ignoreRuntimeInputDefaultsAttr))
		})
	}
}
