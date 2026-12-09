package repo_rule_branch

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

func ResourceRepoBranchRule() *schema.Resource {
	resource := &schema.Resource{
		Description:   "Resource for creating a Harness Repo Branch Rule.",
		ReadContext:   resourceRepoBranchRuleRead,
		CreateContext: resourceRepoBranchRuleCreateOrUpdate,
		UpdateContext: resourceRepoBranchRuleCreateOrUpdate,
		DeleteContext: resourceRepoBranchRuleDelete,
		Importer:      helpers.RepoRuleResourceImporter,

		Schema: createSchema(),
	}

	helpers.SetMultiLevelDatasourceSchemaWithoutCommonFields(resource.Schema)

	return resource
}

func resourceRepoBranchRuleRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetCodeClientWithContext(ctx)

	orgID := helpers.BuildField(d, "org_id")
	projectID := helpers.BuildField(d, "project_id")
	repoIdentifier := d.Get("repo_identifier").(string)

	var rule code.OpenapiRule
	var resp *http.Response
	var err error
	if repoIdentifier == "" {
		rule, resp, err = c.RulesApi.SpaceRuleGet(
			ctx,
			c.AccountId,
			d.Id(),
			&code.RulesApiSpaceRuleGetOpts{
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	} else {
		rule, resp, err = c.RepositoryApi.RuleGet(
			ctx,
			c.AccountId,
			repoIdentifier,
			d.Id(),
			&code.RepositoryApiRuleGetOpts{
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	}
	if err != nil {
		return helpers.HandleCodeReadApiError(err, d, resp)
	}

	readRepoBranchRule(d, &rule, orgID.Value(), projectID.Value(), repoIdentifier)
	return nil
}

func resourceRepoBranchRuleCreateOrUpdate(
	ctx context.Context,
	d *schema.ResourceData,
	meta interface{},
) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetCodeClientWithContext(ctx)
	var err error
	var rule code.OpenapiRule
	var resp *http.Response

	id := d.Id()
	orgID := helpers.BuildField(d, "org_id")
	projectID := helpers.BuildField(d, "project_id")
	repoIdentifier := d.Get("repo_identifier").(string)
	body, err := buildRepoBranchRuleBody(d)
	if err != nil {
		return helpers.HandleApiError(err, d, nil)
	}
	if repoIdentifier == "" && id != "" && body.RepoTarget == nil {
		body.RepoTarget = &code.ProtectionRepoTarget{}
	}
	// determine what type of write the change requires
	if repoIdentifier == "" {
		if id != "" {
			rule, resp, err = c.RulesApi.SpaceRuleUpdate(
				ctx,
				c.AccountId,
				id,
				&code.RulesApiSpaceRuleUpdateOpts{
					Body:              optional.NewInterface(body),
					OrgIdentifier:     orgID,
					ProjectIdentifier: projectID,
				},
			)
		} else {
			rule, resp, err = c.RulesApi.SpaceRuleAdd(
				ctx,
				c.AccountId,
				&code.RulesApiSpaceRuleAddOpts{
					Body:              optional.NewInterface(body),
					OrgIdentifier:     orgID,
					ProjectIdentifier: projectID,
				},
			)
		}
	} else if id != "" {
		// update rule
		rule, resp, err = c.RepositoryApi.RuleUpdate(
			ctx,
			c.AccountId,
			repoIdentifier,
			id,
			&code.RepositoryApiRuleUpdateOpts{
				Body:              optional.NewInterface(body),
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	} else {
		// create rule
		rule, resp, err = c.RepositoryApi.RuleAdd(
			ctx,
			c.AccountId,
			repoIdentifier,
			&code.RepositoryApiRuleAddOpts{
				Body:              optional.NewInterface(body),
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	}
	if err != nil {
		return helpers.HandleApiError(err, d, resp)
	}

	readRepoBranchRule(d, &rule, orgID.Value(), projectID.Value(), repoIdentifier)
	return nil
}

func resourceRepoBranchRuleDelete(
	ctx context.Context,
	d *schema.ResourceData,
	meta interface{},
) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetCodeClientWithContext(ctx)

	var resp *http.Response
	var err error
	repoIdentifier := d.Get("repo_identifier").(string)
	orgID := helpers.BuildField(d, "org_id")
	projectID := helpers.BuildField(d, "project_id")
	if repoIdentifier == "" {
		resp, err = c.RulesApi.SpaceRuleDelete(
			ctx,
			c.AccountId,
			d.Id(),
			&code.RulesApiSpaceRuleDeleteOpts{
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	} else {
		resp, err = c.RepositoryApi.RuleDelete(
			ctx,
			c.AccountId,
			repoIdentifier,
			d.Id(),
			&code.RepositoryApiRuleDeleteOpts{
				OrgIdentifier:     orgID,
				ProjectIdentifier: projectID,
			},
		)
	}
	if err != nil {
		return helpers.HandleCodeDeleteApiError(err, d, resp)
	}

	return nil
}

func buildRepoBranchRuleBody(d *schema.ResourceData) (*code.OpenapiRule, error) {
	ruleType := code.BRANCH_OpenapiRuleType
	state, err := convertState(d.Get("state").(string))
	if err != nil {
		return nil, err
	}
	ruleDef, err := buildRepoBranchRuleDef(d)
	if err != nil {
		return nil, err
	}
	return &code.OpenapiRule{
		Definition:  ruleDef,
		Description: d.Get("description").(string),
		Identifier:  d.Get("identifier").(string),
		Pattern:     buildPattern(d),
		RepoTarget:  buildRepoTarget(d),
		State:       &state,
		Type_:       &ruleType,
	}, nil
}

func buildRepoTarget(d *schema.ResourceData) *code.ProtectionRepoTarget {
	target := extractSubSchemaSet(d, "repo_target")
	if len(target) == 0 {
		return nil
	}
	return &code.ProtectionRepoTarget{
		Include: buildRepoTargetFilter(target["include"]),
		Exclude: buildRepoTargetFilter(target["exclude"]),
	}
}

func buildRepoTargetFilter(value interface{}) *code.ProtectionRepoTargetFilter {
	set, ok := value.(*schema.Set)
	if !ok || set.Len() == 0 {
		return nil
	}
	filter := set.List()[0].(map[string]interface{})
	return &code.ProtectionRepoTargetFilter{
		Ids:      convertSliceToInt32(filter["ids"].([]interface{})),
		Patterns: interfaceSliceToString(filter["patterns"].([]interface{})),
	}
}

func convertSliceToInt32(values []interface{}) []int32 {
	result := make([]int32, 0, len(values))
	for _, value := range values {
		result = append(result, int32(value.(int)))
	}
	return result
}

func buildPattern(d *schema.ResourceData) *code.ProtectionPattern {
	patterns := extractSubSchemaSet(d, "pattern")
	return &code.ProtectionPattern{
		Default_: patterns["default_branch"].(bool),
		Exclude:  interfaceSliceToString(patterns["exclude"].([]interface{})),
		Include:  interfaceSliceToString(patterns["include"].([]interface{})),
	}
}

func convertState(s string) (code.EnumRuleState, error) {
	switch s {
	case "active", "":
		return code.ACTIVE_EnumRuleState, nil
	case "monitor":
		return code.MONITOR_EnumRuleState, nil
	case "disabled":
		return code.MONITOR_EnumRuleState, nil
	default:
		return code.ACTIVE_EnumRuleState, fmt.Errorf("encountered unknown state %q", s)
	}
}

type branchRule struct {
	Bypass    *code.ProtectionDefBypass
	Lifecycle *code.ProtectionDefLifecycle
	Pullreq   *code.ProtectionDefPullReq
}

func buildRepoBranchRuleDef(d *schema.ResourceData) (*code.OpenapiRuleDefinition, error) {
	rules := extractSubSchemaSet(d, "policies")
	bypass := extractSubSchemaSet(d, "bypass")

	// if rules != nil {
	rule := &code.OpenapiRuleDefinition{ProtectionBranch: code.ProtectionBranch(branchRule{
		Bypass: &code.ProtectionDefBypass{
			RepoOwners: false,
			UserIds:    []int32{},
		},
		Lifecycle: &code.ProtectionDefLifecycle{},
		Pullreq:   &code.ProtectionDefPullReq{},
	})}

	rule.Lifecycle = &code.ProtectionDefLifecycle{
		CreateForbidden: rules["block_branch_creation"].(bool),
		UpdateForbidden: rules["require_pull_request"].(bool),
		DeleteForbidden: rules["block_branch_deletion"].(bool),
	}
	mergeMethod, err := convertToEnumMergeMethod(rules["allow_merge_strategies"].([]interface{}))
	if err != nil {
		return nil, err
	}
	rule.Pullreq = &code.ProtectionDefPullReq{
		Approvals: &code.ProtectionDefApprovals{
			RequireCodeOwners:      rules["require_code_owners"].(bool),
			RequireLatestCommit:    rules["require_latest_commit_approval"].(bool),
			RequireMinimumCount:    int32(rules["require_minimum_approval_count"].(int)),
			RequireNoChangeRequest: rules["require_no_change_request"].(bool),
		},
		Comments: &code.ProtectionDefComments{
			RequireResolveAll: rules["require_resolve_all_comments"].(bool),
		},
		Merge: &code.ProtectionDefMerge{
			DeleteBranch:      rules["delete_branch_on_merge"].(bool),
			StrategiesAllowed: mergeMethod,
		},
		StatusChecks: &code.ProtectionDefStatusChecks{
			RequireIdentifiers: convertSliceToString(rules["require_status_checks"].([]interface{})),
		},
	}

	if bypass != nil {
		rule.Bypass.RepoOwners = bypass["repo_owners"].(bool)
		rule.Bypass.UserIds = convertToInt32Slice(bypass["user_ids"].([]interface{}))
	}
	return rule, nil
}

func convertToEnumMergeMethod(s []interface{}) ([]code.EnumMergeMethod, error) {
	list := make([]code.EnumMergeMethod, len(s))

	for i, v := range s {
		switch strings.ToLower(v.(string)) {
		case "merge":
			list[i] = code.MERGE_EnumMergeMethod
		case "rebase":
			list[i] = code.REBASE_EnumMergeMethod
		case "squash":
			list[i] = code.SQUASH_EnumMergeMethod
		// 2025-12-12
		// Added support for `fast-forward` merge strategy. Unable to use the SDK method
		// as it does not exist in the SDK at this time.
		case "fast-forward":
			list[i] = code.FAST_FORWARD_EnumMergeMethod
		default:
			return list, fmt.Errorf("invalid merge method encountered %s", v)
		}
	}
	return list, nil
}

func convertToInt32Slice(i []interface{}) []int32 {
	list := make([]int32, 0, len(i))

	for _, v := range i {
		list = append(list, v.(int32))
	}

	return list
}

func convertSliceToString(i []interface{}) []string {
	list := make([]string, 0, len(i))

	for _, v := range i {
		list = append(list, v.(string))
	}

	return list
}

func extractSubSchemaSet(d *schema.ResourceData, key string) map[string]interface{} {
	set := d.Get(key).(*schema.Set)
	list := set.List()
	if len(list) == 0 {
		return *new(map[string]interface{})
	}
	elem := list[0]
	return elem.(map[string]interface{})
}

func readRepoBranchRule(d *schema.ResourceData, rule *code.OpenapiRule, orgId string, projectId string, repoIdentifier string) {
	d.SetId(rule.Identifier)
	d.Set("org_id", orgId)
	d.Set("project_id", projectId)
	d.Set("repo_identifier", repoIdentifier)
	d.Set("identifier", rule.Identifier)
	d.Set("created", rule.Created)
	d.Set("created_by", rule.CreatedBy.Id)
	d.Set("description", rule.Description)
	d.Set("state", rule.State)
	d.Set("updated", rule.Updated)
	if rule.Pattern != nil {
		pattern := map[string]interface{}{}
		pattern["include"] = rule.Pattern.Include
		pattern["exclude"] = rule.Pattern.Exclude
		pattern["default_branch"] = rule.Pattern.Default_
		d.Set("pattern", []interface{}{pattern})
	}
	readRepoTarget(d, rule.RepoTarget)
	bypass := map[string]interface{}{}
	bypass["repo_owners"] = rule.Definition.Bypass.RepoOwners
	bypass["user_ids"] = rule.Definition.Bypass.UserIds
	d.Set("bypass", []interface{}{bypass})

	rules := map[string]interface{}{}
	rules["block_branch_creation"] = rule.Definition.Lifecycle.CreateForbidden
	rules["block_branch_deletion"] = rule.Definition.Lifecycle.DeleteForbidden
	rules["require_pull_request"] = rule.Definition.Lifecycle.UpdateForbidden
	rules["require_minimum_approval_count"] = rule.Definition.Pullreq.Approvals.RequireMinimumCount
	rules["require_code_owners"] = rule.Definition.Pullreq.Approvals.RequireCodeOwners
	rules["require_latest_commit_approval"] = rule.Definition.Pullreq.Approvals.RequireLatestCommit
	rules["require_no_change_request"] = rule.Definition.Pullreq.Approvals.RequireNoChangeRequest
	rules["require_resolve_all_comments"] = rule.Definition.Pullreq.Comments.RequireResolveAll
	rules["require_status_checks"] = rule.Definition.Pullreq.StatusChecks.RequireIdentifiers
	rules["allow_merge_strategies"] = rule.Definition.Pullreq.Merge.StrategiesAllowed
	rules["delete_branch_on_merge"] = rule.Definition.Pullreq.Merge.DeleteBranch
	d.Set("policies", []interface{}{rules})
}

func readRepoTarget(d *schema.ResourceData, repoTarget *code.ProtectionRepoTarget) {
	if repoTarget == nil {
		d.Set("repo_target", nil)
		return
	}
	include := readRepoTargetFilter(repoTarget.Include)
	exclude := readRepoTargetFilter(repoTarget.Exclude)
	if include == nil && exclude == nil {
		d.Set("repo_target", nil)
		return
	}
	d.Set("repo_target", []interface{}{map[string]interface{}{
		"include": include,
		"exclude": exclude,
	}})
}

func readRepoTargetFilter(filter *code.ProtectionRepoTargetFilter) []interface{} {
	if filter == nil || (len(filter.Ids) == 0 && len(filter.Patterns) == 0) {
		return nil
	}
	return []interface{}{map[string]interface{}{
		"ids":      filter.Ids,
		"patterns": filter.Patterns,
	}}
}

func interfaceSliceToString(ds []interface{}) []string {
	list := make([]string, 0)

	for _, v := range ds {
		list = append(list, v.(string))
	}

	return list
}

func repoTargetFilterSchema(description string) *schema.Schema {
	return &schema.Schema{
		Description: description,
		Type:        schema.TypeSet,
		Optional:    true,
		MaxItems:    1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"ids": {
					Description: "Numeric repository IDs.",
					Type:        schema.TypeList,
					Optional:    true,
					Elem: &schema.Schema{
						Type:         schema.TypeInt,
						ValidateFunc: validation.IntBetween(math.MinInt32, math.MaxInt32),
					},
				},
				"patterns": {
					Description: "Globstar repository name patterns.",
					Type:        schema.TypeList,
					Optional:    true,
					Elem:        &schema.Schema{Type: schema.TypeString},
				},
			},
		},
	}
}

func createSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"repo_identifier": {
			Description: "Repo identifier of the repository. Omit to manage a rule at the org or project scope.",
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
		},
		"repo_target": {
			Description:   "Repositories to which an org or project rule applies.",
			Type:          schema.TypeSet,
			Optional:      true,
			MaxItems:      1,
			ConflictsWith: []string{"repo_identifier"},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"include": repoTargetFilterSchema("Repositories to include in the rule."),
					"exclude": repoTargetFilterSchema("Repositories to exclude from the rule."),
				},
			},
		},
		"identifier": {
			Description: "Identifier of the rule.",
			Type:        schema.TypeString,
			Required:    true,
		},
		"description": {
			Description: "Description of the rule.",
			Type:        schema.TypeString,
			Optional:    true,
		},
		"state": {
			Description: "State of the rule (active, disable, monitor).",
			Type:        schema.TypeString,
			Required:    true,
		},
		"pattern": {
			Description: "Pattern of branch to which rule will apply.",
			Type:        schema.TypeSet,
			Optional:    true,
			//AtLeastOneOf: []string{"default_branch", "include", "exclude"},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"default_branch": {
						Description: "Should rule apply to default branch of the repository.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"include": {
						Description: "Globstar branch patterns on which rules will be applied.",
						Type:        schema.TypeList,
						Optional:    true,
						Elem:        &schema.Schema{Type: schema.TypeString},
					},
					"exclude": {
						Description: "Globstar branch patterns on which rules will NOT be applied.",
						Type:        schema.TypeList,
						Optional:    true,
						Elem:        &schema.Schema{Type: schema.TypeString},
					},
				},
			},
		},
		"bypass": {
			Description: "List of users who can bypass this rule.",
			Type:        schema.TypeSet,
			Required:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"repo_owners": {
						Description: "Allow users with repository edit permission to bypass.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"user_ids": {
						Description: "List of user ids with who can bypass.",
						Type:        schema.TypeList,
						Optional:    true,
						Elem:        &schema.Schema{Type: schema.TypeString},
					},
				},
			},
		},
		"policies": {
			Description: "Policies to be applied for this rule.",
			Type:        schema.TypeSet,
			Required:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"block_branch_creation": {
						Description: "Only allow users with bypass permission to create matching branches.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"block_branch_deletion": {
						Description: "Only allow users with bypass permission to delete matching branches.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_pull_request": {
						Description: "Do not allow any changes to matching branches without a pull request.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_minimum_approval_count": {
						Description: "Require approval on pull requests from a minimum number of reviewers.",
						Type:        schema.TypeInt,
						Optional:    true,
					},
					"require_code_owners": {
						Description: "Require approval on pull requests from one reviewer for each codeowner rule.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_latest_commit_approval": {
						Description: "Require re-approval when there are new changes in the pull request.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_no_change_request": {
						Description: "Require all request for changes have been resolved.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_resolve_all_comments": {
						Description: "All comments on a pull request must be resolved before it can be merged.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
					"require_status_checks": {
						Description: "Selected status checks must pass before a pull request can be merged.",
						Type:        schema.TypeList,
						Optional:    true,
						Elem:        &schema.Schema{Type: schema.TypeString},
					},
					"allow_merge_strategies": {
						Description: "Limit which merge strategies are available to merge a pull request(Any of squash, rebase, merge).",
						Type:        schema.TypeList,
						Optional:    true,
						Elem:        &schema.Schema{Type: schema.TypeString},
					},
					"delete_branch_on_merge": {
						Description: "Automatically delete the source branch of a pull request after it is merged.",
						Type:        schema.TypeBool,
						Optional:    true,
					},
				},
			},
		},
		"created_by": {
			Description: "ID of the user who created the rule.",
			Type:        schema.TypeInt,
			Computed:    true,
		},
		"created": {
			Description: "Timestamp when the rule was created.",
			Type:        schema.TypeInt,
			Computed:    true,
		},
		"updated_by": {
			Description: "ID of the user who updated the rule.",
			Type:        schema.TypeInt,
			Computed:    true,
		},
		"updated": {
			Description: "Timestamp when the rule was updated.",
			Type:        schema.TypeInt,
			Computed:    true,
		},
	}
}
