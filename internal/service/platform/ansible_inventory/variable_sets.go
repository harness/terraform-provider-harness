package ansible_inventory

import (
	"context"
	"net/http"
	"sort"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/service/platform/config_variable_set"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func inventoryAttachments(c *nextgen.APIClient, d *schema.ResourceData) config_variable_set.AttachmentAPI {
	org := d.Get("org_id").(string)
	project := d.Get("project_id").(string)
	identifier := d.Get("identifier").(string)
	return config_variable_set.AttachmentAPI{
		Show: func(ctx context.Context) ([]string, *http.Response, error) {
			resp, httpResp, err := c.AnsibleApi.AnsibleShowInventoryConfigurationVariableSets(ctx, org, project, identifier, c.AccountId)
			if err != nil {
				return nil, httpResp, err
			}
			sort.SliceStable(resp.VariableSets, func(i, j int) bool {
				return resp.VariableSets[i].Priority < resp.VariableSets[j].Priority
			})
			refs := make([]string, 0, len(resp.VariableSets))
			for _, vs := range resp.VariableSets {
				refs = append(refs, vs.VariableSet)
			}
			return refs, httpResp, nil
		},
		Update: func(ctx context.Context, refs []string) (*http.Response, error) {
			return c.AnsibleApi.AnsibleUpdateInventoryConfigurationVariableSets(ctx,
				nextgen.UpdateInventoryConfigurationVariableSetsRequest{VariableSets: refs},
				c.AccountId, org, project, identifier)
		},
	}
}

func dataSourceAnsibleInventoryRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	diags := resourceAnsibleInventoryRead(ctx, d, meta)
	if diags.HasError() {
		return diags
	}
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
	return append(diags, config_variable_set.ReadAttachmentsForDataSource(ctx, d, inventoryAttachments(c, d))...)
}
