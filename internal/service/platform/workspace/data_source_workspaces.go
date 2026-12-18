package workspace

import (
	"context"
	"fmt"
	"net/url"

	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/utils"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// DataSourceWorkspaces lists workspaces using the List Workspaces API and exposes
// identifiers along with all relevant summary fields returned by that API.
func DataSourceWorkspaces() *schema.Resource {
	return &schema.Resource{
		Description: "Data source for listing workspaces.",

		ReadContext: dataSourceWorkspacesRead,

		Schema: map[string]*schema.Schema{
			"org_id": {
				Description: "Organization Identifier",
				Type:        schema.TypeString,
				Required:    true,
			},
			"project_id": {
				Description: "Project Identifier",
				Type:        schema.TypeString,
				Required:    true,
			},
			"search_term": {
				Description: "Filter workspaces by a case-insensitive partial match on the workspace name or identifier.",
				Type:        schema.TypeString,
				Optional:    true,
			},
			"tags": {
				Description: "Match any listed tag. Use a bare key (e.g. `team`) for any value or `key:value` (e.g. `env:prod`) for an exact, case-sensitive value.",
				Type:        schema.TypeList,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
			"status": {
				Description: "Match any listed workspace status, such as `active`, `inactive`, `drifted` or `apply_needed`. When combined with tags or search_term, all filter groups must match.",
				Type:        schema.TypeList,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
			"identifiers": {
				Description: "List of workspace identifiers matching the filters.",
				Type:        schema.TypeList,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
			"workspaces": {
				Description: "List of workspaces matching the filters.",
				Type:        schema.TypeList,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"account_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"identifier": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"name": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"org_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"project_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"description": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"status": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"tags": {
							Description: "Tags associated with the workspace.",
							Type:        schema.TypeMap,
							Computed:    true,
							Elem:        &schema.Schema{Type: schema.TypeString},
						},
						"created": {
							Type:     schema.TypeInt,
							Computed: true,
						},
						"updated": {
							Type:     schema.TypeInt,
							Computed: true,
						},
					},
				},
			},
		},
	}
}

func dataSourceWorkspacesRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	orgID := d.Get("org_id").(string)
	projectID := d.Get("project_id").(string)
	filters := workspaceFilters{
		searchTerm: d.Get("search_term").(string),
		tags:       utils.InterfaceSliceToStringSlice(d.Get("tags").([]interface{})),
		statuses:   utils.InterfaceSliceToStringSlice(d.Get("status").([]interface{})),
	}

	workspaces, httpResp, err := findWorkspaces(ctx, orgID, projectID, c.AccountId, c.WorkspaceApi, filters)
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	var (
		identifiers []string
		items       []map[string]interface{}
	)

	for _, ws := range workspaces {
		identifiers = append(identifiers, ws.Identifier)
		items = append(items, map[string]interface{}{
			"account_id":  ws.Account,
			"identifier":  ws.Identifier,
			"name":        ws.Name,
			"org_id":      ws.Org,
			"project_id":  ws.Project,
			"description": ws.Description,
			"status":      ws.Status,
			"tags":        ws.Tags,
			"created":     ws.Created,
			"updated":     ws.Updated,
		})
	}

	if err := d.Set("identifiers", identifiers); err != nil {
		return diag.FromErr(err)
	}
	if err := d.Set("workspaces", items); err != nil {
		return diag.FromErr(err)
	}

	// Preserve existing IDs for callers using only search_term.
	id := fmt.Sprintf("%s/%s/%s", orgID, projectID, filters.searchTerm)
	if len(filters.tags) > 0 || len(filters.statuses) > 0 {
		query := url.Values{"tags": filters.tags, "status": filters.statuses}
		id = fmt.Sprintf("%s/%s/%s?%s", orgID, projectID, url.PathEscape(filters.searchTerm), query.Encode())
	}
	d.SetId(id)
	return nil
}
