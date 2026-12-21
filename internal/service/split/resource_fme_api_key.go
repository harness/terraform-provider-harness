package split

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	splitsdk "github.com/harness/harness-go-sdk/harness/split"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// ResourceFMEApiKey creates and deletes a Split API key (server-side or client-side only).
func ResourceFMEApiKey() *schema.Resource {
	return &schema.Resource{
		Description: "Create and delete a Harness FME SDK API key through the FME v4 SDK API keys API. Only `server_side` and `client_side` keys are supported. The raw key value is only available immediately after create, in the sensitive `api_key` attribute. The resource `id` is `org_id/project_id/environment_id/name` and never contains the credential. Keys are deleted by name. Names are unique per account and must not contain `%`, `/` or `\\`. Import id format: `org_id/project_id/environment_id/name`. The legacy formats `org_id/project_id/<key>` and `org_id/project_id/environment_id/api_key_type/name/key_id` are still accepted and rewritten to the name-based format. Three-segment ids use the key to read legacy metadata. Six-segment ids ignore the final `key_id` segment. An imported key has no `api_key` value, because the credential cannot be read back.",

		CreateContext: resourceFMEApiKeyCreate,
		ReadContext:   resourceFMEApiKeyRead,
		DeleteContext: resourceFMEApiKeyDelete,

		Importer: &schema.ResourceImporter{
			StateContext: resourceFMEApiKeyImport,
		},

		Schema: map[string]*schema.Schema{
			"org_id": {
				Description: "Harness organization identifier.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"project_id": {
				Description: "Harness project identifier.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"name": {
				Description: "API key display name.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"api_key_type": {
				Description: "Split API key type. Must be `server_side` or `client_side`.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				ValidateFunc: validation.StringInSlice([]string{
					"server_side",
					"client_side",
				}, false),
			},
			"environment_id": {
				Description: "Split environment ID the key is scoped to.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"api_key": {
				Description: "The secret API key value (only set on initial create).",
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
			},
			"key_id": {
				Description: "Same as `id`: `org_id/project_id/environment_id/name`. Earlier provider versions stored the live SDK credential here; state from those versions is rewritten to this non-secret value on the next refresh. Still marked sensitive for backward compatibility. The `api_key` attribute continues to hold the credential in state, so protect state files.",
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func resourceFMEApiKeyImport(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	client, diags := SplitClientFromMeta(ctx, meta)
	if diags.HasError() {
		return nil, fmt.Errorf("split client: %v", diags)
	}
	parts := strings.Split(d.Id(), "/")
	var orgID, projectID, keyID, envID, apiKeyType, name string
	switch len(parts) {
	case 4:
		scope, keyName, ok := parseFMEAPIKeyID(d.Id())
		if !ok {
			return nil, fmt.Errorf("harness_fme_api_key import id must be org_id/project_id/environment_id/name with no empty segment (got %q)", d.Id())
		}
		found, err := v4FindAPIKey(ctx, client, scope, keyName)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, fmt.Errorf("cannot import harness_fme_api_key %q: no SDK API key with that name in environment %q", keyName, scope.EnvironmentID)
		}
		orgID, projectID, envID, name = scope.OrgID, scope.ProjectID, scope.EnvironmentID, keyName
		apiKeyType = strings.ToLower(found.Type)
	case 3:
		var err error
		orgID, projectID, keyID, err = ParseImportID3(d.Id())
		if err != nil {
			return nil, err
		}
		var ok bool
		var getErr error
		name, apiKeyType, envID, ok, getErr = tryGetAPIKeyMetadata(client, keyID)
		if getErr != nil {
			return nil, getErr
		}
		if !ok {
			return nil, fmt.Errorf(
				"cannot import harness_fme_api_key %s/%s/%s: could not read key metadata from Split (use org_id/project_id/environment_id/name, or org_id/project_id/environment_id/api_key_type/name/key_id with six segments; api_key_type must be server_side or client_side; name must not contain '/')",
				orgID, projectID, fmeRedactedSecret,
			)
		}
	case 6:
		var err error
		orgID, projectID, envID, apiKeyType, name, keyID, err = ParseImportID6(d.Id())
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf(
			"harness_fme_api_key import id must be org_id/project_id/environment_id/name, legacy org_id/project_id/key_id, or legacy org_id/project_id/environment_id/api_key_type/name/key_id (got %d segments)",
			len(parts),
		)
	}
	if apiKeyType != "server_side" && apiKeyType != "client_side" {
		return nil, fmt.Errorf("import: api_key_type must be server_side or client_side, got %q", apiKeyType)
	}
	if err := d.Set("org_id", orgID); err != nil {
		return nil, err
	}
	if err := d.Set("project_id", projectID); err != nil {
		return nil, err
	}
	if err := d.Set("environment_id", envID); err != nil {
		return nil, err
	}
	if err := d.Set("api_key_type", apiKeyType); err != nil {
		return nil, err
	}
	if err := d.Set("name", name); err != nil {
		return nil, err
	}
	// keyID (3 and 6 segment formats) may be a live credential and is intentionally not kept.
	_ = keyID
	id := buildFMEAPIKeyID(fmeAPIKeyScope{OrgID: orgID, ProjectID: projectID, EnvironmentID: envID}, name)
	d.SetId(id)
	if err := d.Set("key_id", id); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

const splitAPIKeysPath = "/internal/api/v2/apiKeys"

// tryGetAPIKeyMetadata loads name, api key type, and environment id via GET when the Split Admin API supports it.
func tryGetAPIKeyMetadata(client *splitsdk.APIClient, keyID string) (name, apiKeyType, envID string, ok bool, err error) {
	u := client.BasePath + splitAPIKeysPath + "/" + url.PathEscape(keyID)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return "", "", "", false, redactFMESecret(err, keyID)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", false, redactFMESecret(err, keyID)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", "", false, redactFMESecret(err, keyID)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return parseSplitAPIKeyMetadataJSON(body)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return "", "", "", false, nil
	default:
		return "", "", "", false, redactFMESecret(fmt.Errorf("api key metadata: %d %s", resp.StatusCode, string(body)), keyID)
	}
}

func parseSplitAPIKeyMetadataJSON(body []byte) (name, apiKeyType, envID string, ok bool, err error) {
	var payload struct {
		Name         string `json:"name"`
		ApiKeyType   string `json:"apiKeyType"`
		Type         string `json:"type"`
		Environments []struct {
			ID string `json:"id"`
		} `json:"environments"`
		EnvironmentIDs []string `json:"environmentIds"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", "", "", false, err
	}
	kt := payload.ApiKeyType
	if kt == "" {
		kt = payload.Type
	}
	env := ""
	switch {
	case len(payload.Environments) > 0:
		env = payload.Environments[0].ID
	case len(payload.EnvironmentIDs) > 0:
		env = payload.EnvironmentIDs[0]
	}
	if payload.Name == "" || kt == "" || env == "" {
		return "", "", "", false, nil
	}
	return payload.Name, kt, env, true, nil
}

func fmeAPIKeyScopeFromSchema(d *schema.ResourceData) fmeAPIKeyScope {
	return fmeAPIKeyScope{
		OrgID:         d.Get("org_id").(string),
		ProjectID:     d.Get("project_id").(string),
		EnvironmentID: d.Get("environment_id").(string),
	}
}

func resourceFMEApiKeyCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := SplitClientFromMeta(ctx, meta)
	if diags.HasError() {
		return diags
	}
	name := d.Get("name").(string)
	if err := validateFMEAPIKeyName(name); err != nil {
		return diag.FromErr(err)
	}
	scope := fmeAPIKeyScopeFromSchema(d)
	key, err := v4CreateAPIKey(ctx, client, scope, name, d.Get("api_key_type").(string))
	if err != nil {
		return diag.FromErr(err)
	}
	// The id is name-based and non-secret. The credential is only stored in the sensitive api_key attribute.
	id := buildFMEAPIKeyID(scope, name)
	d.SetId(id)
	if err := d.Set("key_id", id); err != nil {
		return diag.FromErr(err)
	}
	if err := d.Set("api_key", key); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceFMEApiKeyRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := SplitClientFromMeta(ctx, meta)
	if diags.HasError() {
		return diags
	}
	scope := fmeAPIKeyScopeFromSchema(d)
	name := d.Get("name").(string)
	found, err := v4FindAPIKey(ctx, client, scope, name)
	if err != nil {
		return diag.FromErr(err)
	}
	if found == nil {
		d.SetId("")
		return nil
	}
	// State written by earlier provider versions has the live credential as the id and key_id.
	// Both are rebuilt from non-secret attributes, so the next refresh replaces them.
	id := buildFMEAPIKeyID(scope, name)
	d.SetId(id)
	if err := d.Set("key_id", id); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceFMEApiKeyDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := SplitClientFromMeta(ctx, meta)
	if diags.HasError() {
		return diags
	}
	if err := v4DeleteAPIKey(ctx, client, fmeAPIKeyScopeFromSchema(d), d.Get("name").(string)); err != nil {
		return diag.FromErr(fmt.Errorf("api key delete: %w", err))
	}
	return nil
}
