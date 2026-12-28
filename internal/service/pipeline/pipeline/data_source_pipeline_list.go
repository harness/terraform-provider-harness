package pipeline

import (
	"context"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourcePipelineList() *schema.Resource {
	resource := &schema.Resource{
		Description: "Data source for retrieving a list of Harness pipelines. Leave out `project_id` to list org pipelines, and both `org_id` and `project_id` to list account pipelines.",

		ReadContext: dataSourcePipelineListRead,

		Schema: map[string]*schema.Schema{
			"pipelines": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"identifier": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"name": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
			"page": {
				Type:     schema.TypeInt,
				Optional: true,
			},
			"limit": {
				Type:     schema.TypeInt,
				Optional: true,
			},
		},
	}

	helpers.SetMultiLevelDatasourceSchema(resource.Schema)

	return resource
}

func dataSourcePipelineListRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	var err error
	var httpResp *http.Response

	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	page := d.Get("page").(int)

	limit := optional.EmptyInt32()
	if v, ok := d.GetOk("limit"); ok {
		limit = optional.NewInt32(int32(v.(int)))
	}

	resp, httpResp, err := listPipelines(ctx, c, org_id, project_id, optional.NewInt32(int32(page)), limit)

	var output = resp
	var pipelines []map[string]interface{}
	for _, v := range output {
		newPipeline := map[string]interface{}{
			"identifier": v.Identifier,
			"name":       v.Name,
		}

		pipelines = append(pipelines, newPipeline)
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	if pipelines == nil {
		d.SetId("")
		d.MarkNewResource()
		return nil
	}

	d.SetId(pipelineListID(c.AccountId, org_id, project_id))
	d.Set("pipelines", pipelines)

	return nil
}

// pipelineListID keeps the old ID (the project) for project lists.
func pipelineListID(accountID, org, project string) string {
	switch {
	case project != "":
		return project
	case org != "":
		return "org/" + org
	default:
		return "account/" + accountID
	}
}
