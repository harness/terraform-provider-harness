package project

import (
	"context"
	"fmt"
	"net/http"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	builder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourceProject() *schema.Resource {
	fields := map[string]*schema.Schema{
		"color": {
			Description: "Color of the project.",
			Type:        schema.TypeString,
			Computed:    true,
		},
		"modules": {
			Description: "Modules in the project.",
			Type:        schema.TypeSet,
			Computed:    true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
	}
	helpers.SetOrgLevelDataSourceSchema(fields)

	r, err := builder.NewDataSourceProvider(builder.DataSourceProviderDefinition{
		Description:        "Data source for retrieving a Harness project.",
		Schema:             fields,
		ReadApiCallerFn:    readProjectData,
		ApplyStateMappings: applyProjectState,
		GetResourceID:      func(d *schema.ResourceData) (string, error) { return d.Get("identifier").(string), nil },
	})
	if err != nil {
		panic(err)
	}
	return r
}

func readProjectData(ctx context.Context, d *schema.ResourceData, meta interface{}, _ builder.ResourceProviderImplData) (builder.ResourceState, error) {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	id, name := d.Get("identifier").(string), d.Get("name").(string)
	var obj *nextgen.Project
	var resp *http.Response
	var err error
	switch {
	case id != "":
		obj, resp, err = getProject(ctx, c, id, d.Get("org_id").(string))
	case name != "":
		var result *nextgen.ProjectResponse
		result, resp, err = c.ProjectApi.GetProjectByName(ctx, c.AccountId, d.Get("org_id").(string), name)
		if result != nil {
			obj = result.Project
		}
	default:
		return nil, fmt.Errorf("either identifier or name must be specified")
	}
	if err != nil {
		if diags := helpers.HandleApiError(err, d, resp); diags.HasError() {
			return nil, fmt.Errorf("%s", diags[0].Summary)
		}
		return nil, err
	}
	if obj == nil || obj.Identifier == "" {
		return nil, fmt.Errorf("project not found")
	}
	// The builder derives the ID before applying the remaining state mappings.
	if id == "" {
		if err := d.Set("identifier", obj.Identifier); err != nil {
			return nil, err
		}
	}
	return obj, nil
}
