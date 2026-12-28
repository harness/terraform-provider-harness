package helpers

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pipelineChildTestResource(parentField string) *schema.Resource {
	return &schema.Resource{Schema: map[string]*schema.Schema{
		"identifier": {Type: schema.TypeString, Optional: true},
		"org_id":     {Type: schema.TypeString, Optional: true},
		"project_id": {Type: schema.TypeString, Optional: true},
		parentField:  {Type: schema.TypeString, Optional: true},
	}}
}

func TestPipelineChildImporter(t *testing.T) {
	cases := []struct {
		name, id, org, project, parent, identifier string
	}{
		{"account", "p1/is1", "", "", "p1", "is1"},
		{"org", "o1/p1/is1", "o1", "", "p1", "is1"},
		{"project", "o1/pr1/p1/is1", "o1", "pr1", "p1", "is1"},
	}
	for _, parentField := range []string{"pipeline_id", "target_id"} {
		importer := newPipelineChildImporter(parentField)
		for _, tc := range cases {
			t.Run(parentField+"/"+tc.name, func(t *testing.T) {
				d := pipelineChildTestResource(parentField).TestResourceData()
				d.SetId(tc.id)
				out, err := importer.State(d, nil)
				require.NoError(t, err)
				require.Len(t, out, 1)
				assert.Equal(t, tc.identifier, d.Id())
				assert.Equal(t, tc.identifier, d.Get("identifier"))
				assert.Equal(t, tc.org, d.Get("org_id"))
				assert.Equal(t, tc.project, d.Get("project_id"))
				assert.Equal(t, tc.parent, d.Get(parentField))
			})
		}
	}
}

func TestPipelineChildImporterReturnsSetErrors(t *testing.T) {
	resource := &schema.Resource{Schema: map[string]*schema.Schema{
		"identifier":  {Type: schema.TypeString, Optional: true},
		"pipeline_id": {Type: schema.TypeString, Optional: true},
	}}
	d := resource.TestResourceData()
	d.SetId("o1/p1/is1")
	_, err := PipelineChildResourceImporter.State(d, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "setting org_id during import")
}

func TestMultiLevelSchemasRequireOrgWithProject(t *testing.T) {
	setters := map[string]func(map[string]*schema.Schema){
		"resource":                   SetMultiLevelResourceSchema,
		"data_source":                SetMultiLevelDatasourceSchema,
		"data_source_required_id":    SetMultiLevelDatasourceSchemaIdentifierRequired,
		"data_source_without_common": SetMultiLevelDatasourceSchemaWithoutCommonFields,
	}
	for name, setter := range setters {
		t.Run(name, func(t *testing.T) {
			s := map[string]*schema.Schema{}
			setter(s)
			require.Equal(t, []string{"org_id"}, s["project_id"].RequiredWith)
		})
	}
}

func TestPipelineChildImporterRejectsBadIds(t *testing.T) {
	for _, id := range []string{"is1", "a/b/c/d/e", "o1//is1", "/is1"} {
		d := pipelineChildTestResource("pipeline_id").TestResourceData()
		d.SetId(id)
		_, err := PipelineChildResourceImporter.State(d, nil)
		assert.Error(t, err, id)
	}
}
