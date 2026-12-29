package config_variable_set

import (
	"context"

	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourceConfigVariableSet() *schema.Resource {
	resource := &schema.Resource{
		Description: `Data source for retrieving Configuration Variable Sets.

The Configuration Variable Set is looked up with ` + "`identifier`" + ` at the scope implied by ` + "`org_id`" + ` and ` + "`project_id`" + `:
omit both for an account level set, set ` + "`org_id`" + ` for an org level set, and set both for a project level set.

The exported ` + "`id`" + ` is the bare identifier. When attaching an account or org level set to an Ansible inventory or
playbook, prefix it with ` + "`account.`" + ` or ` + "`org.`" + `.`,

		ReadContext: dataSourceConfigVariableSetRead,

		Schema: map[string]*schema.Schema{
			"type": {
				Description: "Configuration product the set belongs to.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"environment_variable": {
				Description: "Environment variables configured on the Configuration Variable Set.",
				Type:        schema.TypeSet,
				Computed:    true,
				Elem:        variableSchema(true),
			},
			"ansible_variable": {
				Description: "Ansible variables configured on the Configuration Variable Set.",
				Type:        schema.TypeSet,
				Computed:    true,
				Elem:        variableSchema(true),
			},
		},
	}

	helpers.SetMultiLevelDatasourceSchemaIdentifierRequired(resource.Schema)
	delete(resource.Schema, "tags")
	resource.Schema["name"].Computed = true
	resource.Schema["name"].Description = "Name of the Configuration Variable Set."
	resource.Schema["identifier"].Description = "Identifier of the Configuration Variable Set. Do not include a scope prefix here; use org_id and project_id to select the scope."
	resource.Schema["org_id"].Description = "Organization identifier of the organization the Configuration Variable Set resides in. Leave empty to look up an account level set."
	resource.Schema["project_id"].Description = "Project identifier of the project the Configuration Variable Set resides in. Leave empty to look up an account or org level set."
	resource.Schema["description"].Description = "Description of the Configuration Variable Set."

	return resource
}

func dataSourceConfigVariableSetRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	resp, httpResp, err := getConfigVariableSet(ctx, c, getScope(d), d.Get("identifier").(string))
	if err != nil {
		return parseError(err, httpResp)
	}

	readConfigVariableSet(d, &resp)
	return nil
}
