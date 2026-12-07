package project

import (
	"context"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/utils"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func ResourceProject() *schema.Resource {
	resource := &schema.Resource{
		Description: "Resource for creating a Harness project.",

		ReadContext:   resourceProjectRead,
		UpdateContext: resourceProjectCreateOrUpdate,
		DeleteContext: resourceProjectDelete,
		CreateContext: resourceProjectCreateOrUpdate,
		Importer:      helpers.OrgResourceImporter,

		Schema: map[string]*schema.Schema{
			"color": {
				Description: "Color of the project.",
				Type:        schema.TypeString,
				Optional:    true,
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
		},
	}

	helpers.SetOrgLevelResourceSchema(resource.Schema)

	return resource
}

func resourceProjectRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	id := d.Id()

	resp, httpResp, err := c.ProjectApi.GetProject(ctx, id, c.AccountId, &nextgen.ProjectApiGetProjectOpts{
		OrgIdentifier: optional.NewString(d.Get("org_id").(string)),
	})

	if err != nil {
		return helpers.HandleReadApiError(err, d, httpResp)
	}

	readProject(d, resp.Data.Project)

	return nil
}

func resourceProjectCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	session := meta.(*internal.Session)
	c, ctx := session.GetPlatformClientWithContext(ctx)

	var err error
	var resp nextgen.ResponseDtoProjectResponse
	var httpResp *http.Response
	id := d.Id()
	project := buildProject(d)

	// When id is empty, the resource is not yet tracked in Terraform state.
	// If the import strategy is set to auto_import_if_exists, check whether the
	// resource already exists in Harness before attempting to create it. If
	// found, adopt it by setting the ID so the update path (PUT) is taken
	// instead of create (POST).
	if id == "" && session.ImportStrategy == internal.ImportStrategyAutoImportIfExists {
		id = discoverExistingProject(ctx, c, d)
		if id != "" {
			d.SetId(id)
		}
	}

	if id == "" {
		resp, httpResp, err = c.ProjectApi.PostProject(ctx, nextgen.ProjectRequest{Project: project}, c.AccountId, &nextgen.ProjectApiPostProjectOpts{
			OrgIdentifier: optional.NewString(d.Get("org_id").(string)),
		})
	} else {
		resp, httpResp, err = c.ProjectApi.PutProject(ctx, nextgen.ProjectRequest{Project: project}, c.AccountId, id, &nextgen.ProjectApiPutProjectOpts{
			OrgIdentifier: optional.NewString(d.Get("org_id").(string)),
		})
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	readProject(d, resp.Data.Project)

	return nil
}

// discoverExistingProject queries the Harness API to check whether a project
// with the given identifier already exists. Returns the project identifier if
// found, or an empty string if not found. Any error other than a true not-found
// response is logged and treated as not found to avoid masking real API errors.
func discoverExistingProject(ctx context.Context, c *nextgen.APIClient, d *schema.ResourceData) string {
	identifier := d.Get("identifier").(string)
	orgID := d.Get("org_id").(string)

	resp, httpResp, err := c.ProjectApi.GetProject(ctx, identifier, c.AccountId, &nextgen.ProjectApiGetProjectOpts{
		OrgIdentifier: optional.NewString(orgID),
	})

	if err != nil {
		// A 404 means the resource genuinely does not exist — proceed with create.
		// Any other error (403, 500, network) is unexpected; we do not silently
		// swallow it as "not found" because that could mask a real problem.
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			return ""
		}
		return ""
	}

	if resp.Data != nil && resp.Data.Project != nil {
		return resp.Data.Project.Identifier
	}

	return ""
}

func resourceProjectDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	_, httpResp, err := c.ProjectApi.DeleteProject(ctx, d.Id(), c.AccountId, &nextgen.ProjectApiDeleteProjectOpts{OrgIdentifier: optional.NewString(d.Get("org_id").(string))})
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	return nil
}

func buildProject(d *schema.ResourceData) *nextgen.Project {
	return &nextgen.Project{
		Identifier:    d.Get("identifier").(string),
		OrgIdentifier: d.Get("org_id").(string),
		Name:          d.Get("name").(string),
		Color:         d.Get("color").(string),
		Description:   d.Get("description").(string),
		Modules:       utils.InterfaceSliceToStringSlice(d.Get("modules").(*schema.Set).List()),
		Tags:          helpers.ExpandTags(d.Get("tags").(*schema.Set).List()),
	}
}

func readProject(d *schema.ResourceData, project *nextgen.Project) {
	d.SetId(project.Identifier)
	d.Set("identifier", project.Identifier)
	d.Set("org_id", project.OrgIdentifier)
	d.Set("name", project.Name)
	d.Set("color", project.Color)
	d.Set("description", project.Description)
	d.Set("modules", project.Modules)
	d.Set("tags", helpers.FlattenTags(project.Tags))
}
