package triggers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/antihax/optional"
	"github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Project triggers keep using the v0 trigger API (harness-go-sdk). Account and
// org triggers have no v0 endpoint, so they use the v1 API
// (harness-openapi-go-client): only org_id set = org, neither set = account.

func isProjectTrigger(d *schema.ResourceData) bool {
	return d.Get("project_id").(string) != ""
}

func scopedTriggerRead(ctx context.Context, d *schema.ResourceData, meta interface{}, id string, notFoundRemoves bool) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)
	org := d.Get("org_id").(string)
	pipeline := d.Get("target_id").(string)

	var resp nextgen.TriggerGetResponseBody
	var httpResp *http.Response
	var err error
	if org != "" {
		resp, httpResp, err = c.OrgTriggersApi.GetTriggerOrg(ctx, org, pipeline, id,
			&nextgen.OrgTriggersApiGetTriggerOrgOpts{HarnessAccount: optional.NewString(c.AccountId)})
	} else {
		resp, httpResp, err = c.AccountTriggersApi.GetTriggerAccount(ctx, pipeline, id,
			&nextgen.AccountTriggersApiGetTriggerAccountOpts{HarnessAccount: optional.NewString(c.AccountId)})
	}

	if notFoundRemoves && httpResp != nil && httpResp.StatusCode == 404 {
		d.SetId("")
		d.MarkNewResource()
		return nil
	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}
	if err := readScopedTrigger(d, &resp); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func scopedTriggerCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)
	org := d.Get("org_id").(string)
	pipeline := d.Get("target_id").(string)
	id := d.Id()
	acc := optional.NewString(c.AccountId)
	ignoreError := optional.NewBool(d.Get("ignore_error").(bool))

	identifier := d.Get("identifier").(string)
	name := d.Get("name").(string)
	description := d.Get("description").(string)
	yaml := d.Get("yaml").(string)
	tags := helpers.ExpandTags(d.Get("tags").(*schema.Set).List())
	executor := buildScopedExecutorInfo(d, c.AccountId)

	var httpResp *http.Response
	var err error
	if id == "" {
		body := nextgen.TriggerCreateRequestBody{
			Identifier: identifier, Name: name, Description: description,
			Yaml: yaml, Tags: tags, ExecutorInfo: executor,
		}
		if org != "" {
			_, httpResp, err = c.OrgTriggersApi.CreateTriggerOrg(ctx, body, org, pipeline,
				&nextgen.OrgTriggersApiCreateTriggerOrgOpts{HarnessAccount: acc, IgnoreError: ignoreError})
		} else {
			_, httpResp, err = c.AccountTriggersApi.CreateTriggerAccount(ctx, body, pipeline,
				&nextgen.AccountTriggersApiCreateTriggerAccountOpts{HarnessAccount: acc, IgnoreError: ignoreError})
		}
	} else {
		body := nextgen.TriggerUpdateRequestBody{
			Identifier: identifier, Name: name, Description: description,
			Yaml: yaml, Tags: tags, ExecutorInfo: executor,
		}
		if org != "" {
			_, httpResp, err = c.OrgTriggersApi.UpdateTriggerOrg(ctx, body, org, pipeline, id,
				&nextgen.OrgTriggersApiUpdateTriggerOrgOpts{HarnessAccount: acc, IgnoreError: ignoreError})
		} else {
			_, httpResp, err = c.AccountTriggersApi.UpdateTriggerAccount(ctx, body, pipeline, id,
				&nextgen.AccountTriggersApiUpdateTriggerAccountOpts{HarnessAccount: acc, IgnoreError: ignoreError})
		}
	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}
	// Record the ID before waiting, so a cancelled context after a successful
	// create still leaves the trigger in state instead of orphaning it.
	d.SetId(identifier)

	if id == "" {
		// Same pause as the project path, to avoid duplicate webhook creation.
		select {
		case <-ctx.Done():
			return diag.FromErr(ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}

	return scopedTriggerRead(ctx, d, meta, identifier, false)
}

func scopedTriggerDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)
	org := d.Get("org_id").(string)
	pipeline := d.Get("target_id").(string)
	acc := optional.NewString(c.AccountId)

	var httpResp *http.Response
	var err error
	if org != "" {
		httpResp, err = c.OrgTriggersApi.DeleteTriggerOrg(ctx, org, pipeline, d.Id(),
			&nextgen.OrgTriggersApiDeleteTriggerOrgOpts{HarnessAccount: acc})
	} else {
		httpResp, err = c.AccountTriggersApi.DeleteTriggerAccount(ctx, pipeline, d.Id(),
			&nextgen.AccountTriggersApiDeleteTriggerAccountOpts{HarnessAccount: acc})
	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}
	return nil
}

func buildScopedExecutorInfo(d *schema.ResourceData, accountId string) *nextgen.TriggerExecutorInfo {
	v, ok := d.Get("executor_info").([]interface{})
	if !ok || len(v) == 0 || v[0] == nil {
		return nil
	}
	m := v[0].(map[string]interface{})
	info := &nextgen.TriggerExecutorInfo{
		Type_: m["type"].(string),
		Uuid:  m["identifier"].(string),
	}
	if info.Type_ == "SERVICE_ACCOUNT" {
		info.AccountIdentifier = accountId
		info.OrgIdentifier, _ = m["org_id"].(string)
		info.ProjectIdentifier, _ = m["project_id"].(string)
	}
	return info
}

// readScopedTrigger sets state from the v1 get response. Like the project path,
// it leaves description and tags alone. The response has no webhook_url or
// executor_info, so those keep their configured values.
func readScopedTrigger(d *schema.ResourceData, t *nextgen.TriggerGetResponseBody) error {
	d.SetId(t.Identifier)
	set := map[string]interface{}{
		"identifier": t.Identifier,
		"name":       t.Name,
		"org_id":     t.Org,
		"project_id": t.Project,
		"target_id":  t.Pipeline,
	}
	if t.Trigger != nil {
		set["yaml"] = t.Trigger.Yaml
	}
	for k, v := range set {
		if err := d.Set(k, v); err != nil {
			return fmt.Errorf("error setting %s: %w", k, err)
		}
	}
	return nil
}
