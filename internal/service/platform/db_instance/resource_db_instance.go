package dbinstance

import (
	"context"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/dbops"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func ResourceDBInstance() *schema.Resource {
	resource := &schema.Resource{
		Description: "Resource for creating a Harness DBDevOps Instance.",

		ReadContext:   resourceDBInstanceRead,
		UpdateContext: resourceDBInstanceCreateOrUpdate,
		DeleteContext: resourceDBInstanceDelete,
		CreateContext: resourceDBInstanceCreateOrUpdate,
		Importer:      helpers.DBInstanceResourceImporter,

		Schema: map[string]*schema.Schema{
			"schema": {
				Description: "The identifier of the parent database schema",
				Type:        schema.TypeString,
				Required:    true,
			},
			"branch": {
				Description:   "The branch of changeSet repository",
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"commit_sha", "git_tag"},
			},
			"commit_sha": {
				Description:   "The commit SHA to pin the changelog to a specific revision. Mutually exclusive with branch and git_tag.",
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"branch", "git_tag"},
			},
			"git_tag": {
				Description:   "The git tag to pin the changelog to a specific tagged revision. Mutually exclusive with branch and commit_sha.",
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"branch", "commit_sha"},
			},
			"connector": {
				Description: "The connector to database",
				Type:        schema.TypeString,
				Required:    true,
			},
			"context": {
				Description: "The liquibase context",
				Type:        schema.TypeString,
				Optional:    true,
			},
			"substitute_properties": {
				Description: "The properties to substitute in changelog migration script",
				Type:        schema.TypeMap,
				Optional:    true,
			},
			"connector_inputs": {
				Description: "Values for the inputs defined on the JDBC connector (`inputs` on `harness_platform_connector_jdbc`), keyed by input name. The connector URL references them as `<+dbInstanceInputs.<name>>`. Inputs not set here use the connector's default.",
				Type:        schema.TypeMap,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
		},
	}

	helpers.SetProjectLevelResourceSchema(resource.Schema)

	return resource
}

func resourceDBInstanceRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetDBOpsClientWithContext(ctx)

	localVarOptionals := dbops.DatabaseInstanceApiV1GetProjDbSchemaInstanceOpts{
		HarnessAccount: optional.NewString(meta.(*internal.Session).AccountId),
	}

	resp, httpResp, err := c.DatabaseInstanceApi.V1GetProjDbSchemaInstance(ctx, d.Get("org_id").(string), d.Get("project_id").(string), d.Get("schema").(string), d.Id(), &localVarOptionals)

	if err != nil {
		return helpers.HandleDBOpsReadApiError(err, d, httpResp)
	}

	readDBInstance(d, &resp)

	return nil
}

func resourceDBInstanceCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetDBOpsClientWithContext(ctx)

	var err error
	var resp dbops.DbInstanceOut
	var httpResp *http.Response
	id := d.Id()
	dbInstance := buildDbInstance(d)

	if id == "" {
		localVarOptionals := dbops.DatabaseInstanceApiV1CreateProjDbSchemaInstanceOpts{
			HarnessAccount: optional.NewString(meta.(*internal.Session).AccountId),
		}
		resp, httpResp, err = c.DatabaseInstanceApi.V1CreateProjDbSchemaInstance(ctx, *dbInstance, d.Get("org_id").(string), d.Get("project_id").(string), d.Get("schema").(string), &localVarOptionals)
	} else {
		localVarOptionals := dbops.DatabaseSchemaApiV1UpdateProjDbSchemaInstanceOpts{
			HarnessAccount: optional.NewString(meta.(*internal.Session).AccountId),
		}
		resp, httpResp, err = c.DatabaseSchemaApi.V1UpdateProjDbSchemaInstance(ctx, buildDbInstanceUpdateBody(dbInstance, d.HasChange("connector_inputs")), d.Get("org_id").(string), d.Get("project_id").(string), d.Get("schema").(string), d.Id(), &localVarOptionals)
	}

	if err != nil {
		return helpers.HandleDBOpsApiError(err, d, httpResp)
	}

	readDBInstance(d, &resp)

	return nil
}

func resourceDBInstanceDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetDBOpsClientWithContext(ctx)

	localVarOptionals := dbops.DatabaseInstanceApiV1DeleteProjDbSchemaInstanceOpts{
		HarnessAccount: optional.NewString(meta.(*internal.Session).AccountId),
	}

	httpResp, err := c.DatabaseInstanceApi.V1DeleteProjDbSchemaInstance(ctx, d.Get("org_id").(string), d.Get("project_id").(string), d.Get("schema").(string), d.Id(), &localVarOptionals)
	if err != nil {
		return helpers.HandleDBOpsApiError(err, d, httpResp)
	}

	return nil
}

func buildDbInstance(d *schema.ResourceData) *dbops.DbInstanceIn {

	substituteProperties := make(map[string]string)
	if props, ok := d.GetOk("substitute_properties"); ok {
		if propsMap, isMap := props.(map[string]interface{}); isMap {
			if propsMap != nil && len(propsMap) > 0 {
				for k, v := range propsMap {
					if strVal, isStr := v.(string); isStr {
						substituteProperties[k] = strVal
					}
				}
			}
		}
	}

	return &dbops.DbInstanceIn{
		Identifier:           d.Get("identifier").(string),
		Name:                 d.Get("name").(string),
		Tags:                 helpers.ExpandTags(d.Get("tags").(*schema.Set).List()),
		Branch:               d.Get("branch").(string),
		CommitSha:            d.Get("commit_sha").(string),
		GitTag:               d.Get("git_tag").(string),
		Connector:            d.Get("connector").(string),
		Context:              d.Get("context").(string),
		SubstituteProperties: substituteProperties,
		ConnectorInputs:      expandConnectorInputs(d.Get("connector_inputs")),
	}
}

// dbInstanceUpdateBody is the update request body. The service leaves connectorInputs untouched when the
// field is omitted and clears it when it is `{}`, but DbInstanceIn drops an empty map (omitempty). The
// pointer field here shadows the embedded one so an empty map can still be sent.
type dbInstanceUpdateBody struct {
	dbops.DbInstanceIn
	ConnectorInputs *map[string]string `json:"connectorInputs,omitempty"`
}

// buildDbInstanceUpdateBody sends connectorInputs when it has values, and sends `{}` when the user removed
// all of them, so the service clears the stored values instead of keeping them.
func buildDbInstanceUpdateBody(dbInstance *dbops.DbInstanceIn, connectorInputsChanged bool) dbInstanceUpdateBody {
	body := dbInstanceUpdateBody{DbInstanceIn: *dbInstance}
	if len(dbInstance.ConnectorInputs) > 0 || connectorInputsChanged {
		inputs := dbInstance.ConnectorInputs
		if inputs == nil {
			inputs = map[string]string{}
		}
		body.ConnectorInputs = &inputs
	}
	return body
}

// expandConnectorInputs returns nil when no connector inputs are configured.
func expandConnectorInputs(raw interface{}) map[string]string {
	inputs, ok := raw.(map[string]interface{})
	if !ok || len(inputs) == 0 {
		return nil
	}
	result := make(map[string]string, len(inputs))
	for k, v := range inputs {
		if strVal, isStr := v.(string); isStr {
			result[k] = strVal
		}
	}
	return result
}

func readDBInstance(d *schema.ResourceData, dbInstance *dbops.DbInstanceOut) {
	d.SetId(dbInstance.Identifier)
	d.Set("identifier", dbInstance.Identifier)
	d.Set("name", dbInstance.Name)
	d.Set("tags", helpers.FlattenTags(dbInstance.Tags))
	d.Set("branch", dbInstance.Branch)
	d.Set("commit_sha", dbInstance.CommitSha)
	d.Set("git_tag", dbInstance.GitTag)
	d.Set("connector", dbInstance.Connector)
	d.Set("context", dbInstance.Context)

	d.Set("substitute_properties", dbInstance.SubstituteProperties)
	d.Set("connector_inputs", dbInstance.ConnectorInputs)
}
