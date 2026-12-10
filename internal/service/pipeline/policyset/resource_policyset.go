package policyset

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"hash/fnv"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/policymgmt"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func ResourcePolicyset() *schema.Resource {
	resource := &schema.Resource{
		Description: "Resource for creating a Harness Policyset.",

		ReadContext:   resourcePolicysetRead,
		UpdateContext: resourcePolicysetCreateOrUpdate,
		DeleteContext: resourcePolicysetDelete,
		CreateContext: resourcePolicysetCreateOrUpdate,
		Importer:      helpers.MultiLevelResourceImporter,
		CustomizeDiff: resourcePolicysetCustomizeDiff,

		Schema: map[string]*schema.Schema{
			"type": {
				Description: "Type for the policyset.",
				Type:        schema.TypeString,
				Required:    true,
				Computed:    false,
			},
			"action": {
				Description: "Action for the policyset.",
				Type:        schema.TypeString,
				Required:    true,
				Computed:    false,
			},
			"enabled": {
				Description: "Enabled for the policyset.",
				Type:        schema.TypeBool,
				Optional:    true,
			},
			"policies": {
				Description: "List of policy identifiers / severity for the policyset. Deprecated: use 'policy_references' instead - this field is order-sensitive and the underlying API does not guarantee a stable order for linked policies across reads, which can produce a plan diff that only reorders entries.",
				Type:        schema.TypeList,
				Computed:    true,
				Optional:    true,
				MinItems:    1,
				Deprecated:  "The 'policies' field is deprecated. Use 'policy_references' instead. This field will be removed in a future version.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"identifier": {
							Description: "Identifier of the policy. For a policy at a broader scope than the policyset, use a scope-qualified identifier (e.g. 'account.my_policy' or 'org.my_policy').",
							Type:        schema.TypeString,
							Optional:    false,
							Required:    true,
						},
						"severity": {
							Description: "Policy failure response - 'warning' for continuation, 'error' for exit",
							Type:        schema.TypeString,
							Optional:    false,
							Required:    true,
						},
					},
				},
			},
			"policy_references": {
				Description: "Set of policy identifiers / severity for the policyset. Order is not significant. Preferred over the deprecated 'policies' field.",
				Type:        schema.TypeSet,
				Optional:    true,
				Computed:    true,
				MinItems:    1,
				Set: func(v interface{}) int {
					var buf bytes.Buffer
					m := v.(map[string]interface{})
					buf.WriteString(fmt.Sprintf("%s-", m["identifier"].(string)))
					buf.WriteString(fmt.Sprintf("%s-", m["severity"].(string)))
					return hashcode(buf.String())
				},
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"identifier": {
							Description: "Identifier of the policy. For a policy at a broader scope than the policyset, use a scope-qualified identifier (e.g. 'account.my_policy' or 'org.my_policy').",
							Type:        schema.TypeString,
							Required:    true,
						},
						"severity": {
							Description: "Policy failure response - 'warning' for continuation, 'error' for exit",
							Type:        schema.TypeString,
							Required:    true,
						},
					},
				},
			},
		},
	}

	helpers.SetMultiLevelResourceSchema(resource.Schema)

	return resource
}

// scopeQualifiedPolicyHint is appended to a not-found error from the call that links policies. A
// bare identifier only resolves at the policy set's own scope.
const scopeQualifiedPolicyHint = "If a linked policy is saved at a broader scope than this policy set, " +
	"use a scope-qualified identifier such as 'account.<policy_id>' or 'org.<policy_id>'."

func resourcePolicysetRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*internal.Session).GetPolicyManagementClient()

	id := d.Id()

	localVarOptionals := policymgmt.PolicysetsApiPolicysetsFindOpts{
		AccountIdentifier: optional.NewString(meta.(*internal.Session).AccountId),
		XApiKey:           optional.NewString(meta.(*internal.Session).PLClient.ApiKey),
	}
	// check for project and org
	if d.Get("project_id").(string) != "" {
		localVarOptionals.ProjectIdentifier = helpers.BuildField(d, "project_id")
	}
	if d.Get("org_id").(string) != "" {
		localVarOptionals.OrgIdentifier = helpers.BuildField(d, "org_id")
	}

	policy, httpResp, err := c.PolicysetsApi.PolicysetsFind(ctx, id, &localVarOptionals)

	if err != nil {
		return helpers.HandlePolicyApiError(err, d, httpResp)
	}

	readPolicyset(d, policy)

	return nil
}

func resourcePolicysetCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*internal.Session).GetPolicyManagementClient()
	var err error
	var responsePolicyset policymgmt.PolicySet
	var httpResp *http.Response
	id := d.Id()

	if id == "" {
		body := policymgmt.CreateRequestBody2{
			Name:        d.Get("name").(string),
			Identifier:  d.Get("identifier").(string),
			Action:      d.Get("action").(string),
			Type_:       d.Get("type").(string),
			Enabled:     d.Get("enabled").(bool),
			Description: d.Get("description").(string),
		}
		localVarOptionals := policymgmt.PolicysetsApiPolicysetsCreateOpts{
			AccountIdentifier: optional.NewString(meta.(*internal.Session).AccountId),

			XApiKey: optional.NewString(meta.(*internal.Session).PLClient.ApiKey),
		}
		// check for project and org
		if d.Get("project_id").(string) != "" {
			localVarOptionals.ProjectIdentifier = helpers.BuildField(d, "project_id")
		}
		if d.Get("org_id").(string) != "" {
			localVarOptionals.OrgIdentifier = helpers.BuildField(d, "org_id")
		}
		createPolicySet, createHttpResp, createErr := c.PolicysetsApi.PolicysetsCreate(ctx, body, &localVarOptionals)
		if createErr != nil {
			return helpers.HandlePolicyApiWriteError(createErr, d, createHttpResp, "")
		}
		id = createPolicySet.Identifier
		// Policies are linked in the update call below. Record the ID now so that if it fails the
		// policy set is tainted and replaced on the next apply, instead of being left behind in Harness.
		d.SetId(id)
	}
	// NB we can only add policies to a policyset after it has been created, so we need to do this in the update.
	// Description is a pointer so an empty value is still sent. The SDK omits a nil or a plain
	// empty string, and the update API is a PATCH, so a missing field would leave the stored description unchanged.
	policies := buildPolicies(d)
	description := d.Get("description").(string)
	body := policymgmt.UpdateRequestBody2{
		Name:        d.Get("name").(string),
		Type_:       d.Get("type").(string),
		Action:      d.Get("action").(string),
		Enabled:     d.Get("enabled").(bool),
		Description: &description,
		Policies:    policies,
	}

	localVarOptionals := policymgmt.PolicysetsApiPolicysetsUpdateOpts{
		AccountIdentifier: optional.NewString(meta.(*internal.Session).AccountId),
		XApiKey:           optional.NewString(meta.(*internal.Session).PLClient.ApiKey),
	}
	if d.Get("project_id").(string) != "" {
		localVarOptionals.ProjectIdentifier = helpers.BuildField(d, "project_id")
	}
	if d.Get("org_id").(string) != "" {
		localVarOptionals.OrgIdentifier = helpers.BuildField(d, "org_id")
	}
	// A 404 on this call usually means a linked policy was not found; a 404 on the find below does not.
	notFoundHint := ""
	if len(policies) > 0 {
		notFoundHint = scopeQualifiedPolicyHint
	}
	httpResp, err = c.PolicysetsApi.PolicysetsUpdate(ctx, body, id, &localVarOptionals)
	if err == nil && httpResp.StatusCode == http.StatusNoContent {
		notFoundHint = ""
		// if we get a 204, we need to get the policy again to get the updated values
		findLocalVarOptionals := policymgmt.PolicysetsApiPolicysetsFindOpts{
			AccountIdentifier: optional.NewString(meta.(*internal.Session).AccountId),
			XApiKey:           optional.NewString(meta.(*internal.Session).PLClient.ApiKey),
		}
		// check for project and org
		if d.Get("project_id").(string) != "" {
			findLocalVarOptionals.ProjectIdentifier = helpers.BuildField(d, "project_id")
		}
		if d.Get("org_id").(string) != "" {
			findLocalVarOptionals.OrgIdentifier = helpers.BuildField(d, "org_id")
		}
		responsePolicyset, httpResp, err = c.PolicysetsApi.PolicysetsFind(ctx, id, &findLocalVarOptionals)
	}

	if err != nil {
		return helpers.HandlePolicyApiWriteError(err, d, httpResp, notFoundHint)
	}

	readPolicyset(d, responsePolicyset)
	return nil
}

// resourcePolicysetCustomizeDiff rejects configs that link the same policy identifier more than
// once within "policies" or "policy_references" - the API only keeps one severity per identifier
// per policyset, so a duplicate block silently loses instead of erroring at plan time.
func resourcePolicysetCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
	if err := checkDuplicatePolicyIdentifiers("policies", severitiesByIdentifierFromList(d.Get("policies").([]interface{}))); err != nil {
		return err
	}
	if err := checkDuplicatePolicyIdentifiers("policy_references", severitiesByIdentifierFromSet(d.Get("policy_references").(*schema.Set))); err != nil {
		return err
	}
	return nil
}

func severitiesByIdentifierFromList(policies []interface{}) map[string][]string {
	severities := map[string][]string{}
	for _, p := range policies {
		m := p.(map[string]interface{})
		identifier := m["identifier"].(string)
		severities[identifier] = append(severities[identifier], m["severity"].(string))
	}
	return severities
}

func severitiesByIdentifierFromSet(policies *schema.Set) map[string][]string {
	severities := map[string][]string{}
	for _, p := range policies.List() {
		m := p.(map[string]interface{})
		identifier := m["identifier"].(string)
		severities[identifier] = append(severities[identifier], m["severity"].(string))
	}
	return severities
}

func checkDuplicatePolicyIdentifiers(field string, severities map[string][]string) error {
	for identifier, sev := range severities {
		if len(sev) > 1 {
			return fmt.Errorf("duplicate policy identifier %q in %s (severities: %s) - each policy may only be linked once per policyset", identifier, field, strings.Join(sev, ", "))
		}
	}
	return nil
}

func buildPolicies(d *schema.ResourceData) []policymgmt.Linkedpolicyidentifier {
	policies := []policymgmt.Linkedpolicyidentifier{}

	if v, ok := d.GetOk("policy_references"); ok {
		policySet := v.(*schema.Set)
		for _, policy := range policySet.List() {
			policyMap := policy.(map[string]interface{})
			policies = append(policies, policymgmt.Linkedpolicyidentifier{
				Identifier: policyMap["identifier"].(string),
				Severity:   policyMap["severity"].(string),
			})
		}
	} else if v, ok := d.GetOk("policies"); ok {
		// Fall back to deprecated policies field for backward compatibility
		for _, policy := range v.([]interface{}) {
			policyMap := policy.(map[string]interface{})
			policies = append(policies, policymgmt.Linkedpolicyidentifier{
				Identifier: policyMap["identifier"].(string),
				Severity:   policyMap["severity"].(string),
			})
		}
	}

	return policies
}

func resourcePolicysetDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c := meta.(*internal.Session).GetPolicyManagementClient()

	localVarOptionals := policymgmt.PolicysetsApiPolicysetsDeleteOpts{
		AccountIdentifier: optional.NewString(meta.(*internal.Session).AccountId),
		XApiKey:           optional.NewString(meta.(*internal.Session).PLClient.ApiKey),
	}
	// check for project and org
	if d.Get("project_id").(string) != "" {
		localVarOptionals.ProjectIdentifier = helpers.BuildField(d, "project_id")
	}
	if d.Get("org_id").(string) != "" {
		localVarOptionals.OrgIdentifier = helpers.BuildField(d, "org_id")
	}
	httpResp, err := c.PolicysetsApi.PolicysetsDelete(ctx, d.Id(), &localVarOptionals)

	if err != nil {
		return helpers.HandlePolicyApiError(err, d, httpResp)
	}

	return nil
}

func readPolicyset(d *schema.ResourceData, policy policymgmt.PolicySet) {
	d.SetId(policy.Identifier)
	_ = d.Set("identifier", policy.Identifier)
	_ = d.Set("org_id", policy.OrgId)
	_ = d.Set("project_id", policy.ProjectId)
	_ = d.Set("name", policy.Name)
	_ = d.Set("description", policy.Description)
	_ = d.Set("action", policy.Action)
	_ = d.Set("type", policy.Type_)
	_ = d.Set("enabled", policy.Enabled)
	_ = d.Set("policies", flattenPolicies(policy.Policies, policy.OrgId, policy.ProjectId, d.Get("policies").([]interface{})))
	_ = d.Set("policy_references", flattenPoliciesForSet(policy.Policies, policy.OrgId, policy.ProjectId))
}

// scopedPolicyIdentifier mirrors the Harness scoping convention: a linked policy's identifier is
// only prefixed when it lives at a broader scope than the policyset referencing it (relative to
// the policyset's own org/project), matching how the UI renders cross-scope references.
func scopedPolicyIdentifier(policy policymgmt.LinkedPolicy, policySetOrgId, policySetProjectId string) string {
	switch {
	case policy.ProjectId != "":
		return policy.Identifier
	case policy.OrgId != "":
		if policy.OrgId == policySetOrgId && policySetProjectId == "" {
			return policy.Identifier
		}
		return "org." + policy.Identifier
	default:
		if policySetOrgId == "" && policySetProjectId == "" {
			return policy.Identifier
		}
		return "account." + policy.Identifier
	}
}

// flattenPolicies builds the (order-sensitive) "policies" list. The policy-mgmt API does not
// guarantee a stable order for linked policies across reads, which otherwise produces a spurious
// reorder-only diff every apply. previousOrder (the current state/config value) is used to pin
// unchanged entries to their prior position; only genuinely new entries fall back to API order.
func flattenPolicies(policies []policymgmt.LinkedPolicy, policySetOrgId, policySetProjectId string, previousOrder []interface{}) []map[string]interface{} {
	position := make(map[string]int, len(previousOrder))
	for i, e := range previousOrder {
		if m, ok := e.(map[string]interface{}); ok {
			if identifier, ok := m["identifier"].(string); ok {
				position[identifier] = i
			}
		}
	}

	policyList := make([]map[string]interface{}, len(policies))
	for i, policy := range policies {
		policyList[i] = map[string]interface{}{
			"identifier": scopedPolicyIdentifier(policy, policySetOrgId, policySetProjectId),
			"severity":   policy.Severity,
		}
	}

	sort.SliceStable(policyList, func(i, j int) bool {
		pi, oki := position[policyList[i]["identifier"].(string)]
		pj, okj := position[policyList[j]["identifier"].(string)]
		if oki && okj {
			return pi < pj
		}
		// known entries sort before unknown (new) ones; ties keep API-returned relative order
		return oki && !okj
	})

	return policyList
}

func flattenPoliciesForSet(policies []policymgmt.LinkedPolicy, policySetOrgId, policySetProjectId string) *schema.Set {
	set := &schema.Set{
		F: schema.HashResource(&schema.Resource{
			Schema: map[string]*schema.Schema{
				"identifier": {
					Type:     schema.TypeString,
					Required: true,
				},
				"severity": {
					Type:     schema.TypeString,
					Required: true,
				},
			},
		}),
	}

	for _, policy := range policies {
		set.Add(map[string]interface{}{
			"identifier": scopedPolicyIdentifier(policy, policySetOrgId, policySetProjectId),
			"severity":   policy.Severity,
		})
	}

	return set
}

// hashcode calculates a hash of the identifier and severity to use as a unique key for the set
func hashcode(s string) int {
	h := fnv.New32a()
	h.Write([]byte(s))
	return int(h.Sum32())
}
