package config_variable_set

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const typeAnsible = "ansible"

var (
	variableKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	valueTypes         = []string{"string", "secret", "boolean", "json", "number"}
)

func ResourceConfigVariableSet() *schema.Resource {
	resource := &schema.Resource{
		Description: `Resource for managing Configuration Variable Sets. A Configuration Variable Set is a reusable group of Ansible variables and environment variables that can be attached to Ansible inventories and playbooks with their ` + "`variable_sets`" + ` attribute.

The Configuration Variable Set is created at the scope implied by ` + "`org_id`" + ` and ` + "`project_id`" + `: omit both for an account level set, set ` + "`org_id`" + ` for an org level set, and set both for a project level set.

A set that is still attached to an inventory or playbook cannot be deleted. Reference the set through this resource's attributes (for example ` + "`harness_platform_config_variable_set.example.id`" + `) so Terraform detaches it before deleting it.`,

		ReadContext:   resourceConfigVariableSetRead,
		CreateContext: resourceConfigVariableSetCreate,
		UpdateContext: resourceConfigVariableSetUpdate,
		DeleteContext: resourceConfigVariableSetDelete,
		Importer:      helpers.MultiLevelResourceImporter,

		Schema: map[string]*schema.Schema{
			"type": {
				Description:  "Configuration product the set belongs to. Only `ansible` is supported. Changing this forces a new resource.",
				Type:         schema.TypeString,
				Optional:     true,
				ForceNew:     true,
				Default:      typeAnsible,
				ValidateFunc: validation.StringInSlice([]string{typeAnsible}, false),
			},
			"environment_variable": {
				Description: "Environment variables set on the Ansible step when the set is attached.",
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        variableSchema(false),
			},
			"ansible_variable": {
				Description: "Ansible variables passed to ansible-playbook as extra-vars when the set is attached. Extra-vars override group and host vars.",
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        variableSchema(false),
			},
		},
	}

	helpers.SetMultiLevelResourceSchema(resource.Schema)
	delete(resource.Schema, "tags")
	resource.Schema["identifier"].Description = "Identifier of the Configuration Variable Set."
	resource.Schema["name"].Description = "Name of the Configuration Variable Set."
	resource.Schema["description"].Description = "Description of the Configuration Variable Set."
	resource.Schema["org_id"].Description = "Organization identifier of the organization the Configuration Variable Set resides in. Changing this forces a new resource."
	resource.Schema["org_id"].ForceNew = true
	resource.Schema["project_id"].Description = "Project identifier of the project the Configuration Variable Set resides in. Changing this forces a new resource."
	resource.Schema["project_id"].ForceNew = true

	return resource
}

func variableSchema(dataSource bool) *schema.Resource {
	s := map[string]*schema.Schema{
		"key": {
			Description: "Key of the variable. Must be unique within the block type of the set.",
			Type:        schema.TypeString,
			Required:    !dataSource,
			Computed:    dataSource,
		},
		"value": {
			Description: "Value of the variable. For secret value types this is a Harness secret reference: `account.<id>` in an account level set, `account.<id>` or `org.<id>` in an org level set, and `account.<id>`, `org.<id>` or `<id>` in a project level set.",
			Type:        schema.TypeString,
			Required:    !dataSource,
			Computed:    dataSource,
		},
		"value_type": {
			Description: "Value type of the variable. One of: string, secret, boolean, json, number. Boolean values must be `true` or `false`, and json values must be valid JSON.",
			Type:        schema.TypeString,
			Required:    !dataSource,
			Computed:    dataSource,
		},
	}
	if !dataSource {
		s["key"].ValidateFunc = validation.StringMatch(variableKeyPattern, "must start with a letter or underscore and contain only letters, digits and underscores")
		s["value_type"].ValidateFunc = validation.StringInSlice(valueTypes, false)
	}
	return &schema.Resource{Schema: s}
}

func resourceConfigVariableSetRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	resp, httpResp, err := getConfigVariableSet(ctx, c, getScope(d), d.Get("identifier").(string))
	if err != nil {
		if isFeatureDisabled(err) {
			return parseError(err, httpResp)
		}
		return helpers.HandleIacmReadApiError(err, d, httpResp)
	}

	readConfigVariableSet(d, &resp)
	return nil
}

func resourceConfigVariableSetCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	req, err := buildCreateRequest(d)
	if err != nil {
		return diag.FromErr(err)
	}

	var httpResp *http.Response
	scope := getScope(d)
	switch scope.level {
	case scopeProject:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsCreateConfigurationVariableSetProjLevel(ctx, req, c.AccountId, scope.org, scope.project)
	case scopeOrg:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsCreateConfigurationVariableSetOrgLevel(ctx, nextgen.CreateConfigurationVariableSetRequestOrgScope(req), c.AccountId, scope.org)
	default:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsCreateConfigurationVariableSetAccountLevel(ctx, nextgen.CreateConfigurationVariableSetRequestAccScope(req), c.AccountId)
	}
	if err != nil {
		return parseError(err, httpResp)
	}

	d.SetId(req.Identifier)
	return resourceConfigVariableSetRead(ctx, d, meta)
}

func resourceConfigVariableSetUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	req, err := buildUpdateRequest(d)
	if err != nil {
		return diag.FromErr(err)
	}

	var httpResp *http.Response
	identifier := d.Get("identifier").(string)
	scope := getScope(d)
	switch scope.level {
	case scopeProject:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsUpdateConfigurationVariableSetProjLevel(ctx, req, c.AccountId, scope.org, scope.project, identifier)
	case scopeOrg:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsUpdateConfigurationVariableSetOrgLevel(ctx, nextgen.UpdateConfigurationVariableSetRequestOrgScope(req), c.AccountId, scope.org, identifier)
	default:
		_, httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsUpdateConfigurationVariableSetAccountLevel(ctx, nextgen.UpdateConfigurationVariableSetRequestAccountScope(req), c.AccountId, identifier)
	}
	if err != nil {
		return parseError(err, httpResp)
	}

	return resourceConfigVariableSetRead(ctx, d, meta)
}

func resourceConfigVariableSetDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	var httpResp *http.Response
	var err error
	identifier := d.Get("identifier").(string)
	scope := getScope(d)
	switch scope.level {
	case scopeProject:
		httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsDeleteConfigurationVariableSetProjLevel(ctx, scope.org, scope.project, identifier, c.AccountId)
	case scopeOrg:
		httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsDeleteConfigurationVariableSetOrgLevel(ctx, scope.org, identifier, c.AccountId)
	default:
		httpResp, err = c.ConfigurationVariableSetsApi.ConfigurationVariableSetsDeleteConfigurationVariableSetAccountLevel(ctx, identifier, c.AccountId)
	}
	if err != nil {
		return parseError(err, httpResp)
	}
	return nil
}

func getConfigVariableSet(ctx context.Context, c *nextgen.APIClient, scope scope, identifier string) (nextgen.ConfigurationVariableSetsGetConfigurationVariableSetAccountLevelResponseBody, *http.Response, error) {
	switch scope.level {
	case scopeProject:
		return c.ConfigurationVariableSetsApi.ConfigurationVariableSetsGetConfigurationVariableSetProjLevel(ctx, scope.org, scope.project, identifier, c.AccountId)
	case scopeOrg:
		return c.ConfigurationVariableSetsApi.ConfigurationVariableSetsGetConfigurationVariableSetOrgLevel(ctx, scope.org, identifier, c.AccountId)
	default:
		return c.ConfigurationVariableSetsApi.ConfigurationVariableSetsGetConfigurationVariableSetAccountLevel(ctx, identifier, c.AccountId)
	}
}

func readConfigVariableSet(d *schema.ResourceData, resp *nextgen.ConfigurationVariableSetsGetConfigurationVariableSetAccountLevelResponseBody) {
	d.SetId(resp.Identifier)
	d.Set("identifier", resp.Identifier)
	d.Set("org_id", resp.Org)
	d.Set("project_id", resp.Project)
	d.Set("name", resp.Name)
	d.Set("description", resp.Description)
	d.Set("type", resp.Type_)
	d.Set("environment_variable", flattenVariables(resp.EnvironmentVariables))
	d.Set("ansible_variable", flattenVariables(resp.Variables))
}

func flattenVariables(vars map[string]nextgen.ConfigurationVariableSetVar) []interface{} {
	out := make([]interface{}, 0, len(vars))
	for key, v := range vars {
		out = append(out, map[string]interface{}{
			"key":        key,
			"value":      v.Value,
			"value_type": v.ValueType,
		})
	}
	return out
}

// buildCreateRequest returns the project scope request; the org and account
// scope requests have the same fields, so callers convert it.
func buildCreateRequest(d *schema.ResourceData) (nextgen.CreateConfigurationVariableSetRequestProjScope, error) {
	env, err := expandVariables(d, "environment_variable")
	if err != nil {
		return nextgen.CreateConfigurationVariableSetRequestProjScope{}, err
	}
	vars, err := expandVariables(d, "ansible_variable")
	if err != nil {
		return nextgen.CreateConfigurationVariableSetRequestProjScope{}, err
	}
	return nextgen.CreateConfigurationVariableSetRequestProjScope{
		Identifier:           d.Get("identifier").(string),
		Name:                 d.Get("name").(string),
		Description:          d.Get("description").(string),
		Type_:                d.Get("type").(string),
		EnvironmentVariables: env,
		Variables:            vars,
	}, nil
}

// buildUpdateRequest always carries the full variable maps: the server
// replaces every variable on update, so an omitted map clears it.
func buildUpdateRequest(d *schema.ResourceData) (nextgen.UpdateConfigurationVariableSetRequestProjScope, error) {
	req, err := buildCreateRequest(d)
	if err != nil {
		return nextgen.UpdateConfigurationVariableSetRequestProjScope{}, err
	}
	return nextgen.UpdateConfigurationVariableSetRequestProjScope{
		Name:                 req.Name,
		Description:          req.Description,
		EnvironmentVariables: req.EnvironmentVariables,
		Variables:            req.Variables,
	}, nil
}

func expandVariables(d *schema.ResourceData, attr string) (map[string]nextgen.ConfigurationVariableSetVar, error) {
	set, ok := d.Get(attr).(*schema.Set)
	if !ok || set.Len() == 0 {
		return nil, nil
	}
	out := make(map[string]nextgen.ConfigurationVariableSetVar, set.Len())
	for _, item := range set.List() {
		m := item.(map[string]interface{})
		key := m["key"].(string)
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%s key %q is set more than once", attr, key)
		}
		out[key] = nextgen.ConfigurationVariableSetVar{
			Key:       key,
			Value:     m["value"].(string),
			ValueType: m["value_type"].(string),
		}
	}
	return out, nil
}

type scopeLevel int

const (
	scopeAccount scopeLevel = iota
	scopeOrg
	scopeProject
)

type scope struct {
	org, project string
	level        scopeLevel
}

func getScope(d *schema.ResourceData) scope {
	s := scope{
		org:     d.Get("org_id").(string),
		project: d.Get("project_id").(string),
	}
	switch {
	case s.org == "":
		s.level = scopeAccount
	case s.project == "":
		s.level = scopeOrg
	default:
		s.level = scopeProject
	}
	return s
}
