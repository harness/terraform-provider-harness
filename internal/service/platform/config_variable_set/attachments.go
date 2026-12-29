package config_variable_set

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/utils"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// AttachmentsKey is the attribute Ansible inventories and playbooks use to
// attach Configuration Variable Sets.
const AttachmentsKey = "variable_sets"

func AttachmentsSchema(dataSource bool, owner string) *schema.Schema {
	if dataSource {
		return &schema.Schema{
			Description: "Configuration Variable Sets attached to the " + owner + ", in priority order. Empty when configuration variable sets are not enabled for the account.",
			Type:        schema.TypeList,
			Computed:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
		}
	}
	return &schema.Schema{
		Description: "Configuration Variable Sets attached to the " + owner + ", in priority order: when two sets define the same key, the one earlier in the list wins. " +
			"Reference account and org level sets as `account.<id>` and `org.<id>`, and project level sets by bare identifier. " +
			"Attachments are only managed when this attribute is set, so sets attached outside Terraform are not reported as drift for configs that leave it out. " +
			"Removing the attribute detaches every set.",
		Type:     schema.TypeList,
		Optional: true,
		Elem:     &schema.Schema{Type: schema.TypeString},
	}
}

// AttachmentAPI is the show and replace calls for one inventory or playbook.
type AttachmentAPI struct {
	Show   func(ctx context.Context) ([]string, *http.Response, error)
	Update func(ctx context.Context, refs []string) (*http.Response, error)
}

// CreateAttachments attaches the configured sets to a newly created owner.
func CreateAttachments(ctx context.Context, d *schema.ResourceData, api AttachmentAPI) diag.Diagnostics {
	refs := expandAttachments(d)
	if len(refs) == 0 {
		return nil
	}
	return updateAttachments(ctx, api, refs)
}

// UpdateAttachments sends the full list when it changed. Removing the
// attribute from config sends an empty list, which detaches everything.
func UpdateAttachments(ctx context.Context, d *schema.ResourceData, api AttachmentAPI) diag.Diagnostics {
	if !d.HasChange(AttachmentsKey) {
		return nil
	}
	return updateAttachments(ctx, api, expandAttachments(d))
}

// ReadAttachments refreshes the attachments only when they are managed, so
// the attachment API is never called for configs that don't use it.
func ReadAttachments(ctx context.Context, d *schema.ResourceData, api AttachmentAPI) diag.Diagnostics {
	if d.Id() == "" {
		return nil
	}
	if _, ok := d.GetOk(AttachmentsKey); !ok {
		return nil
	}
	refs, httpResp, err := api.Show(ctx)
	if err != nil {
		// The owner was just read successfully, so a 404 here means the
		// feature is off rather than the owner being gone.
		return parseError(err, httpResp)
	}
	d.Set(AttachmentsKey, refs)
	return nil
}

// ReadAttachmentsForDataSource always reads the attachments, and reports none
// when the feature is off for the account.
func ReadAttachmentsForDataSource(ctx context.Context, d *schema.ResourceData, api AttachmentAPI) diag.Diagnostics {
	if d.Id() == "" {
		return nil
	}
	refs, httpResp, err := api.Show(ctx)
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			d.Set(AttachmentsKey, []string{})
			return nil
		}
		return parseError(err, httpResp)
	}
	d.Set(AttachmentsKey, refs)
	return nil
}

// ImporterWithAttachments runs base and then records any attached sets, so an
// imported config that lists them plans no changes. Attachments are left
// unset when they can't be read, for example when the feature is off.
func ImporterWithAttachments(base *schema.ResourceImporter, newAPI func(c *nextgen.APIClient, d *schema.ResourceData) AttachmentAPI) *schema.ResourceImporter {
	return &schema.ResourceImporter{
		StateContext: func(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
			result, err := base.State(d, meta)
			if err != nil {
				return nil, err
			}
			c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)
			if refs, _, err := newAPI(c, d).Show(ctx); err == nil && len(refs) > 0 {
				d.Set(AttachmentsKey, refs)
			}
			return result, nil
		},
	}
}

func expandAttachments(d *schema.ResourceData) []string {
	refs := utils.InterfaceSliceToStringSlice(d.Get(AttachmentsKey).([]interface{}))
	if refs == nil {
		refs = []string{}
	}
	return refs
}

func updateAttachments(ctx context.Context, api AttachmentAPI, refs []string) diag.Diagnostics {
	if httpResp, err := api.Update(ctx, refs); err != nil {
		return parseError(err, httpResp)
	}
	return nil
}

func isFeatureDisabled(err error) bool {
	return strings.Contains(iacmErrorMessage(err), "configuration variable sets are not enabled")
}

func iacmErrorMessage(err error) string {
	se, ok := err.(nextgen.GenericSwaggerError)
	if !ok {
		return ""
	}
	iacmErr := nextgen.IacmError{}
	if json.Unmarshal(se.Body(), &iacmErr) != nil {
		return ""
	}
	return iacmErr.Message
}

func parseError(err error, httpResp *http.Response) diag.Diagnostics {
	if httpResp != nil && httpResp.StatusCode == http.StatusUnauthorized {
		return diag.Errorf("%s\nHint:\n1) Please check if token has expired or is wrong.\n2) Harness Provider is misconfigured.", httpResp.Status)
	}
	if httpResp != nil && httpResp.StatusCode == http.StatusForbidden {
		return diag.Errorf("%s\nHint:\n1) Please check if the token has required permission for this operation.\n2) Please check if the token has expired or is wrong.", httpResp.Status)
	}
	if msg := iacmErrorMessage(err); msg != "" {
		if httpResp != nil {
			return diag.Errorf("%s\nHint:\n1) %s", httpResp.Status, msg)
		}
		return diag.Errorf("%s", msg)
	}
	return diag.FromErr(err)
}
