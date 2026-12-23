package organization

import (
	"context"
	"fmt"
	"net/http"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	resourcebuilder "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourceOrganization() *schema.Resource {
	fields := map[string]*schema.Schema{}
	helpers.SetCommonDataSourceSchema(fields)

	r, err := resourcebuilder.NewDataSourceProvider(resourcebuilder.DataSourceProviderDefinition{
		Description:        "Data source for retrieving a Harness organization",
		Schema:             fields,
		ReadApiCallerFn:    readOrganizationData,
		ApplyStateMappings: applyOrganizationState,
		GetResourceID:      organizationID,
	})
	if err != nil {
		panic(err)
	}
	return r
}

func readOrganizationData(ctx context.Context, d *schema.ResourceData, meta interface{}, _ resourcebuilder.ResourceProviderImplData) (resourcebuilder.ResourceState, error) {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	id, name := d.Get("identifier").(string), d.Get("name").(string)
	var obj *nextgen.Organization
	var resp *http.Response
	var err error
	switch {
	case id != "":
		obj, resp, err = getOrganization(ctx, c, id)
	case name != "":
		var result *nextgen.OrganizationResponse
		result, resp, err = c.OrganizationApi.GetOrganizationByName(ctx, c.AccountId, name)
		if result != nil {
			obj = result.Organization
		}
	default:
		return nil, fmt.Errorf("either identifier or name must be specified")
	}
	if err != nil {
		return nil, organizationAPIError(err, d, resp)
	}
	if obj == nil || obj.Identifier == "" {
		return nil, fmt.Errorf("organization not found")
	}
	return obj, nil
}
