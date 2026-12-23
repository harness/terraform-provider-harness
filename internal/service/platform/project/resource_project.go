package project

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/utils"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const ResourceProjectDescription = "Resource for creating a Harness project."

func ResourceProject() *schema.Resource {
	resource, err := resourcebuilder.NewResourceProvider(resourcebuilder.ResourceProviderDefinition{
		Description: ResourceProjectDescription,
		Schema:      projectSchema(),
		Import:      newProjectImportOp(),
		Read:        newProjectReadOp(),
	})
	if err != nil {
		panic(fmt.Sprintf("invalid project resource: %v", err))
	}
	// The v1 builder handles reads and imports. These writes complete synchronously.
	resource.CreateContext = saveProject
	resource.UpdateContext = saveProject
	resource.DeleteContext = deleteProject
	resource.CustomizeDiff = diffProjectIfExists
	return resource
}

func projectSchema() map[string]*schema.Schema {
	fields := map[string]*schema.Schema{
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
	}
	helpers.SetOrgLevelResourceSchema(fields)
	return fields
}

func newProjectImportOp() resourcebuilder.ImportOpDefinition {
	return resourcebuilder.ImportOpDefinition{
		ImporterFn: func(_ context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
			org, id, ok := strings.Cut(d.Id(), "/")
			if !ok || org == "" || id == "" || strings.Contains(id, "/") {
				return nil, fmt.Errorf("expected project import ID org_id/identifier")
			}
			return helpers.OrgResourceImporter.State(d, meta)
		},
	}
}

func newProjectReadOp() resourcebuilder.ReadOpApiDefinition {
	return resourcebuilder.ReadOpApiDefinition{
		ReadApiCallerFn:    readProjectImpl,
		HandleNotFoundFn:   func(v resourcebuilder.ResourceState) bool { return v == nil },
		ApplyStateMappings: applyProjectState,
	}
}

func getProject(ctx context.Context, c *nextgen.APIClient, id, orgID string) (*nextgen.Project, *http.Response, error) {
	resp, httpResp, err := c.ProjectApi.GetProject(ctx, id, c.AccountId, &nextgen.ProjectApiGetProjectOpts{OrgIdentifier: optional.NewString(orgID)})
	if resp.Data == nil {
		return nil, httpResp, err
	}
	return resp.Data.Project, httpResp, err
}

func readProjectImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {
	if d.Id() == "" {
		d.MarkNewResource()
		return nil, nil
	}
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	obj, resp, err := getProject(ctx, c, d.Id(), d.Get("org_id").(string))
	if err != nil {
		if diags := helpers.HandleReadApiError(err, d, resp); diags.HasError() {
			return nil, fmt.Errorf("%s", diags[0].Summary)
		}
		return nil, nil
	}
	return obj, nil
}

func applyProjectState(state resourcebuilder.ResourceState, d *schema.ResourceData) error {
	obj, ok := state.(*nextgen.Project)
	if !ok || obj == nil || obj.Identifier == "" {
		return fmt.Errorf("empty Harness response for project")
	}
	for key, value := range map[string]interface{}{
		"identifier":  obj.Identifier,
		"name":        obj.Name,
		"description": obj.Description,
		"tags":        helpers.FlattenTags(obj.Tags),
		"org_id":      obj.OrgIdentifier,
		"color":       obj.Color,
		"modules":     obj.Modules,
	} {
		if err := d.Set(key, value); err != nil {
			return err
		}
	}
	return nil
}

func validateProjectIdentity(desired, obj *nextgen.Project) error {
	if obj == nil || obj.Identifier == "" {
		return fmt.Errorf("empty Harness response for project")
	}
	if obj.Identifier != desired.Identifier {
		return fmt.Errorf("unexpected remote identifier")
	}
	if obj.OrgIdentifier != desired.OrgIdentifier {
		return fmt.Errorf("unexpected remote org_id")
	}
	return nil
}

// Only a confirmed 404 permits creation. A refresh may also recognize
// legacy error codes, which are insufficient evidence for a new write.
func discoverProject(ctx context.Context, c *nextgen.APIClient, desired *nextgen.Project, strategy string) (*nextgen.Project, bool, error) {
	if strategy != internal.ImportStrategyAutoImportIfExists && strategy != internal.ImportStrategyDiffIfExists {
		return nil, false, fmt.Errorf("invalid import_strategy %q", strategy)
	}
	if c.AccountId == "" || strings.TrimSpace(desired.Identifier) == "" || strings.Contains(desired.Identifier, "/") || strings.TrimSpace(desired.OrgIdentifier) == "" || strings.Contains(desired.OrgIdentifier, "/") {
		return nil, false, fmt.Errorf("cannot discover project without a complete identity")
	}
	obj, resp, err := getProject(ctx, c, desired.Identifier, desired.OrgIdentifier)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("discover project %s: %w", desired.Identifier, err)
	}
	if err := validateProjectIdentity(desired, obj); err != nil {
		return nil, false, err
	}
	changes := projectChanges(desired, obj)
	if strategy == internal.ImportStrategyDiffIfExists {
		if len(changes) == 0 {
			changes = []string{"no configuration differences"}
		}
		return nil, false, fmt.Errorf("diff_if_exists: project %s already exists in Harness (remote -> HCL)\n%s", desired.Identifier, strings.Join(changes, "\n"))
	}
	return obj, len(changes) > 0, nil
}

func projectChanges(desired, remote *nextgen.Project) []string {
	var changes []string
	if desired.Name != remote.Name {
		changes = append(changes, fmt.Sprintf("name: %q -> %q", remote.Name, desired.Name))
	}
	if desired.Description != remote.Description {
		changes = append(changes, fmt.Sprintf("description: %q -> %q", remote.Description, desired.Description))
	}
	if desired.Color != "" && desired.Color != remote.Color {
		changes = append(changes, fmt.Sprintf("color: %q -> %q", remote.Color, desired.Color))
	}
	before, after := helpers.FlattenTags(remote.Tags), helpers.FlattenTags(desired.Tags)
	slices.Sort(before)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		changes = append(changes, fmt.Sprintf("tags: %q -> %q", before, after))
	}
	return changes
}

func diffProjectIfExists(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
	session, ok := meta.(*internal.Session)
	if !ok || session == nil || session.ImportStrategy != internal.ImportStrategyDiffIfExists || d.Id() != "" {
		return nil
	}
	// Unknown expressions are checked during apply once Terraform resolves them.
	if raw := d.GetRawConfig(); !raw.IsNull() && !raw.IsWhollyKnown() {
		return nil
	}
	for _, key := range []string{"identifier", "name", "description", "tags", "org_id"} {
		if !d.NewValueKnown(key) {
			return nil
		}
	}
	c, ctx := session.GetPlatformClientWithContext(ctx)
	_, _, err := discoverProject(ctx, c, buildProject(d.Get), session.ImportStrategy)
	return err
}

func saveProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	session := meta.(*internal.Session)
	c, ctx := session.GetPlatformClientWithContext(ctx)
	id := d.Id()
	desired := buildProject(d.Get)
	if id == "" && session.ImportStrategy != "" {
		remote, changed, err := discoverProject(ctx, c, desired, session.ImportStrategy)
		if err != nil {
			return diag.FromErr(err)
		}
		if remote != nil {
			if !changed {
				return storeProject(d, desired, remote)
			}
			id = remote.Identifier
			desired.Modules = remote.Modules
			if desired.Color == "" {
				desired.Color = remote.Color
			}
		}
	}
	req := nextgen.ProjectRequest{Project: desired}
	var resp nextgen.ResponseDtoProjectResponse
	var httpResp *http.Response
	var err error
	if id == "" {
		resp, httpResp, err = c.ProjectApi.PostProject(ctx, req, c.AccountId, &nextgen.ProjectApiPostProjectOpts{OrgIdentifier: optional.NewString(desired.OrgIdentifier)})
	} else {
		resp, httpResp, err = c.ProjectApi.PutProject(ctx, req, c.AccountId, id, &nextgen.ProjectApiPutProjectOpts{OrgIdentifier: optional.NewString(desired.OrgIdentifier)})
	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}
	if resp.Data == nil {
		return diag.Errorf("empty Harness response for project")
	}
	return storeProject(d, desired, resp.Data.Project)
}

func storeProject(d *schema.ResourceData, desired, obj *nextgen.Project) diag.Diagnostics {
	if err := validateProjectIdentity(desired, obj); err != nil {
		return diag.FromErr(err)
	}
	if err := applyProjectState(obj, d); err != nil {
		return diag.FromErr(err)
	}
	d.SetId(obj.Identifier)
	return nil
}

func deleteProject(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	_, httpResp, err := c.ProjectApi.DeleteProject(ctx, d.Id(), c.AccountId, &nextgen.ProjectApiDeleteProjectOpts{OrgIdentifier: optional.NewString(d.Get("org_id").(string))})
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	d.SetId("")
	return nil
}

func buildProject(get func(string) interface{}) *nextgen.Project {
	return &nextgen.Project{
		Identifier:    get("identifier").(string),
		OrgIdentifier: get("org_id").(string),
		Name:          get("name").(string),
		Color:         get("color").(string),
		Description:   get("description").(string),
		Modules:       utils.InterfaceSliceToStringSlice(get("modules").(*schema.Set).List()),
		Tags:          helpers.ExpandTags(get("tags").(*schema.Set).List()),
	}
}
