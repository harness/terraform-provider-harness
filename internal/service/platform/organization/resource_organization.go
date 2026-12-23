package organization

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const ResourceOrganizationDescription = "Resource for creating a Harness organization."

func ResourceOrganization() *schema.Resource {
	resource, err := resourcebuilder.NewResourceProvider(resourcebuilder.ResourceProviderDefinition{
		Description: ResourceOrganizationDescription,
		Schema:      organizationSchema(),
		Import:      newOrganizationImportOp(),
		Create:      newOrganizationCreateOp(),
		Read:        newOrganizationReadOp(),
		Update:      newOrganizationUpdateOp(),
		Delete:      newOrganizationDeleteOp(),
	})
	if err != nil {
		panic(fmt.Sprintf("invalid organization resource: %v", err))
	}
	return resource
}

func organizationSchema() map[string]*schema.Schema {
	fields := map[string]*schema.Schema{}
	helpers.SetCommonResourceSchema(fields)
	return fields
}

func newOrganizationImportOp() resourcebuilder.ImportOpDefinition {
	return resourcebuilder.ImportOpDefinition{
		ImporterFn: schema.ImportStatePassthroughContext,
	}
}

func organizationID(d *schema.ResourceData) (string, error) {
	return d.Get("identifier").(string), nil
}

func newOrganizationCreateOp() resourcebuilder.CreateOpApiDefinition {
	return resourcebuilder.CreateOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.SyncApiOp,
			ApiCallerFn: createOrganizationImpl,
		},
		GetResourceID: organizationID,
	}
}

func newOrganizationReadOp() resourcebuilder.ReadOpApiDefinition {
	return resourcebuilder.ReadOpApiDefinition{
		ReadApiCallerFn:    readOrganizationImpl,
		ApplyStateMappings: applyOrganizationState,
	}
}

func newOrganizationUpdateOp() resourcebuilder.UpdateOpApiDefinition {
	return resourcebuilder.UpdateOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.SyncApiOp,
			ApiCallerFn: updateOrganizationImpl,
		},
	}
}

func newOrganizationDeleteOp() resourcebuilder.DeleteOpApiDefinition {
	return resourcebuilder.DeleteOpApiDefinition{
		ResourceOpDefinition: resourcebuilder.ResourceOpDefinition{
			ApiOpModel:  resourcebuilder.SyncApiOp,
			ApiCallerFn: deleteOrganizationImpl,
		},
	}
}

func getOrganization(ctx context.Context, c *nextgen.APIClient, id string) (*nextgen.Organization, *http.Response, error) {
	resp, httpResp, err := c.OrganizationApi.GetOrganization(ctx, id, c.AccountId)
	if resp.Data == nil {
		return nil, httpResp, err
	}
	return resp.Data.Organization, httpResp, err
}

func readOrganizationImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	id := d.Id()
	if c.AccountId == "" || strings.TrimSpace(id) == "" || strings.Contains(id, "/") {
		return nil, fmt.Errorf("cannot discover organization without a complete identity")
	}
	obj, resp, err := getOrganization(ctx, c, id)
	if err != nil {
		if organizationNotFound(resp, err) {
			return nil, &resourcebuilder.ResourceNotFound{Err: err}
		}
		return nil, organizationAPIError(err, d, resp)
	}
	if err := validateOrganizationIdentity(id, obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// The organization API can report absence as a 404 or a typed 400.
// Permission, transport and server errors never confirm absence.
func organizationNotFound(resp *http.Response, err error) bool {
	if resp == nil {
		return false
	}
	if resp.StatusCode == http.StatusNotFound {
		return true
	}
	if resp.StatusCode != http.StatusBadRequest {
		return false
	}
	apiErr, ok := err.(nextgen.GenericSwaggerError)
	if !ok {
		return false
	}
	body, parseErr := helpers.ParseErrorBody(apiErr)
	return parseErr == nil && (body.Code == string(nextgen.ErrorCodes.EntityNotFound) || body.Code == string(nextgen.ErrorCodes.ResourceNotFound))
}

func applyOrganizationState(state resourcebuilder.ResourceState, d *schema.ResourceData) error {
	obj, ok := state.(*nextgen.Organization)
	if !ok || obj == nil || obj.Identifier == "" {
		return fmt.Errorf("empty Harness response for organization")
	}
	for key, value := range map[string]interface{}{
		"identifier":  obj.Identifier,
		"name":        obj.Name,
		"description": obj.Description,
		"tags":        helpers.FlattenTags(obj.Tags),
	} {
		if err := d.Set(key, value); err != nil {
			return err
		}
	}
	return nil
}

func validateOrganizationIdentity(id string, obj *nextgen.Organization) error {
	if obj == nil || obj.Identifier == "" {
		return fmt.Errorf("empty Harness response for organization")
	}
	if obj.Identifier != id {
		return fmt.Errorf("unexpected remote identifier")
	}
	return nil
}

func createOrganizationImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) error {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	desired := buildOrganization(d)
	resp, httpResp, err := c.OrganizationApi.PostOrganization(ctx, nextgen.OrganizationRequest{Organization: desired}, c.AccountId)
	return applyOrganizationResponse(d, desired, resp, httpResp, err)
}

func updateOrganizationImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) error {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	desired := buildOrganization(d)
	resp, httpResp, err := c.OrganizationApi.PutOrganization(ctx, nextgen.OrganizationRequest{Organization: desired}, c.AccountId, d.Id(), nil)
	return applyOrganizationResponse(d, desired, resp, httpResp, err)
}

func applyOrganizationResponse(d *schema.ResourceData, desired *nextgen.Organization, resp nextgen.ResponseDtoOrganizationResponse, httpResp *http.Response, err error) error {
	if err != nil {
		return organizationAPIError(err, d, httpResp)
	}
	if resp.Data == nil {
		return fmt.Errorf("empty Harness response for organization")
	}
	if err := validateOrganizationIdentity(desired.Identifier, resp.Data.Organization); err != nil {
		return err
	}
	return applyOrganizationState(resp.Data.Organization, d)
}

func deleteOrganizationImpl(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) error {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	_, resp, err := c.OrganizationApi.DeleteOrganization(ctx, d.Id(), c.AccountId, nil)
	if err != nil {
		return organizationAPIError(err, d, resp)
	}
	return nil
}

func organizationAPIError(err error, d *schema.ResourceData, resp *http.Response) error {
	if diags := helpers.HandleApiError(err, d, resp); diags.HasError() {
		return fmt.Errorf("%s", diags[0].Summary)
	}
	return err
}

func buildOrganization(d *schema.ResourceData) *nextgen.Organization {
	return &nextgen.Organization{
		Identifier:  d.Get("identifier").(string),
		Name:        d.Get("name").(string),
		Description: d.Get("description").(string),
		Tags:        helpers.ExpandTags(d.Get("tags").(*schema.Set).List()),
	}
}
