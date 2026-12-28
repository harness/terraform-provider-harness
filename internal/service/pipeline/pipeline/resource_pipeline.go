package pipeline

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/antihax/optional"
	pipeline_go_sdk "github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"gopkg.in/yaml.v3"

	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
)

func ResourcePipeline() *schema.Resource {
	resource := &schema.Resource{
		Description: "Resource for creating a Harness pipeline. Set `org_id` and `project_id` for a project pipeline, only `org_id` for an org pipeline, or neither for an account pipeline. Account and org pipelines must use V1 YAML (`yaml_version = \"1\"`).",

		ReadContext:   resourcePipelineRead,
		UpdateContext: resourcePipelineCreateOrUpdate,
		DeleteContext: resourcePipelineDelete,
		CreateContext: resourcePipelineCreateOrUpdate,
		Importer: &schema.ResourceImporter{
			State: resourcePipelineImport,
		},
		CustomizeDiff: validatePipelineFieldsMatchYaml,

		Schema: map[string]*schema.Schema{
			"yaml": {
				Description:      "YAML of the pipeline." + helpers.Descriptions.YamlText.String(),
				Type:             schema.TypeString,
				Optional:         true,
				Computed:         true,
				DiffSuppressFunc: pipelineYamlDiffSuppressFunction,
			},
			"yaml_version": {
				Description:  "Pipeline YAML version sent as `version` on create and update. Use `1` for a Harness 3.0 (unified) pipeline and `0` for a legacy pipeline. Defaults to `0`.",
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "0",
				ValidateFunc: validation.StringInSlice([]string{"0", "1"}, false),
			},
			// TF-only flag (not sent to the Harness API). Opt-in so existing pipelines keep
			// strict YAML drift detection unless the customer explicitly enables this.
			"ignore_runtime_input_defaults": {
				Description: "If true, Terraform ignores plan differences when a bare `<+input>` in `yaml` is returned by the API decorated with the template's default/allowed-values expression (for example `<+input>.default(python)` or `<+input>.allowedValues(...)`). Useful for template-based pipelines that leave `templateInputs` as runtime inputs. Defaults to false.",
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
			},
			"store_type": {
				Description: "Whether the pipeline is stored in Git. INLINE pipelines have no git details. Possible values: INLINE, REMOTE.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"git_details": {
				Description: "Contains parameters related to creating an Entity for Git Experience.",
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"branch_name": {
							Description: "Name of the branch.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"file_path": {
							Description: "File path of the Entity in the repository.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"commit_message": {
							Description: "Commit message used for the merge commit.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"base_branch": {
							Description: "Name of the default branch (this checks out a new branch titled by branch_name).",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"connector_ref": {
							Description: "Identifier of the Harness Connector used for CRUD operations on the Entity." + helpers.Descriptions.ConnectorRefText.String(),
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"store_type": {
							Description:  "Specifies whether the Entity is to be stored in Git or not. Possible values: INLINE, REMOTE.",
							Type:         schema.TypeString,
							Optional:     true,
							ValidateFunc: validation.StringInSlice([]string{"INLINE", "REMOTE"}, false),
							Computed:     true,
						},
						"repo_name": {
							Description: "Name of the repository.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"last_object_id": {
							Description: "Last object identifier (for Github). To be provided only when updating Pipeline.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"last_commit_id": {
							Description: "Last commit identifier (for Git Repositories other than Github). To be provided only when updating Pipeline.",
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
						},
						"is_harness_code_repo": {
							Description: "If the repo is harness code.",
							Type:        schema.TypeBool,
							Optional:    true,
							Computed:    true,
						},
					},
				},
			},
			"template_applied": {
				Description: "If true, returns Pipeline YAML with Templates applied on it.",
				Type:        schema.TypeBool,
				Optional:    true,
			},
			"template_applied_pipeline_yaml": {
				Description: "Pipeline YAML after resolving Templates (returned as a String).",
				Type:        schema.TypeString,
				Optional:    true,
			},
			"import_from_git": {
				Description: "Flag to set if importing from Git",
				Type:        schema.TypeBool,
				Optional:    true,
			},
			"git_import_info": {
				Description: "Contains Git Information for importing entities from Git",
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"branch_name": {
							Description: "Name of the branch.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"file_path": {
							Description: "File path of the Entity in the repository.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"connector_ref": {
							Description: "Identifier of the Harness Connector used for importing entity from Git" + helpers.Descriptions.ConnectorRefText.String(),
							Type:        schema.TypeString,
							Optional:    true,
						},
						"repo_name": {
							Description: "Name of the repository.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"is_force_import": {
							Description: "Force import from Git even if the file path is already imported.",
							Type:        schema.TypeBool,
							Optional:    true,
						},
					},
				},
			},
			"pipeline_import_request": {
				Description: "Contains parameters for importing a pipeline",
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"pipeline_name": {
							Description: "Name of the pipeline.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"pipeline_description": {
							Description: "Description of the pipeline.",
							Type:        schema.TypeString,
							Optional:    true,
						},
					},
				},
			},
		},
	}

	helpers.SetMultiLevelResourceSchema(resource.Schema)
	// Moving a pipeline between scopes is a new pipeline.
	resource.Schema["org_id"].ForceNew = true
	resource.Schema["project_id"].ForceNew = true
	resource.Schema["tags"].Description = resource.Schema["tags"].Description + " These should match the tag value passed in the YAML; if this parameter is null or not passed, the tags specified in YAML should also be null."
	return resource
}

func validatePipelineFieldsMatchYaml(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	yamlString := d.Get("yaml").(string)
	if yamlString == "" {
		return nil
	}

	var yamlDocument map[string]any
	if err := yaml.Unmarshal([]byte(yamlString), &yamlDocument); err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}
	// Unified pipeline YAML has a top-level version instead of a legacy pipeline root.
	if version, ok := yamlDocument["version"]; ok && fmt.Sprint(version) == "1" {
		return nil
	}

	yamlFields, err := helpers.ExtractYamlResourceFields(yamlString, "pipeline")
	if err != nil {
		return err
	}

	fields := []struct {
		name      string
		yamlValue string
	}{
		{name: "identifier", yamlValue: yamlFields.Identifier},
		{name: "name", yamlValue: yamlFields.Name},
		{name: "description", yamlValue: yamlFields.Description},
	}
	for _, field := range fields {
		schemaValue := d.Get(field.name).(string)
		if schemaValue != "" && field.yamlValue != "" && schemaValue != field.yamlValue {
			return fmt.Errorf("%s in schema (%q) does not match pipeline.%s in YAML (%q); update %s or pipeline.%s so they match",
				field.name, schemaValue, field.name, field.yamlValue, field.name, field.name)
		}
	}

	return nil
}

// resourcePipelineImport accepts:
//   - Account: <pipeline_id>
//   - Org: <org_id>/<pipeline_id>
//   - Project: <org_id>/<project_id>/<pipeline_id>[/<branch>]
func resourcePipelineImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	var imported []*schema.ResourceData
	var err error
	if parts := strings.Split(d.Id(), "/"); len(parts) >= 3 {
		imported, err = helpers.ProjectResourceImporter.State(d, meta)
	} else {
		imported, err = helpers.MultiLevelResourceImporter.State(d, meta)
	}
	if err != nil {
		return nil, err
	}
	if err := d.Set(ignoreRuntimeInputDefaultsAttr, false); err != nil {
		return nil, err
	}
	return imported, nil
}

func resourcePipelineRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	id := d.Id()
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	template_applied := d.Get("template_applied").(bool)
	var branch_name optional.String
	branch_name = helpers.BuildField(d, "git_details.0.branch_name")
	var store_type = helpers.BuildField(d, "git_details.0.store_type")
	var base_branch = helpers.BuildField(d, "git_details.0.base_branch")
	var commit_message = helpers.BuildField(d, "git_details.0.commit_message")
	var connector_ref = helpers.BuildField(d, "git_details.0.connector_ref")
	var object_id = helpers.BuildField(d, "git_details.0.object_id")
	resp, httpResp, err := getPipeline(ctx, c, org_id, project_id, id, pipelineGetOpts{BranchName: branch_name})

	if httpResp != nil && httpResp.StatusCode == 404 {
		d.SetId("")
		d.MarkNewResource()
		return nil
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}
	print(object_id.Value())

	readPipeline(d, resp, org_id, project_id, template_applied, store_type, base_branch, commit_message, connector_ref)

	return nil
}

func resourcePipelineCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	var err error
	var pipeline_id string
	var branch_name string
	var store_type optional.String
	var base_branch optional.String
	var commit_message optional.String
	var connector_ref optional.String
	var httpResp *http.Response
	id := d.Id()
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	template_applied := d.Get("template_applied").(bool)

	if id == "" {
		if d.Get("import_from_git").(bool) {
			pipeline_id = d.Get("identifier").(string)
			pipeline_import_request_body := createImportFromGitRequest(d)
			branch_name = pipeline_import_request_body.GitImportInfo.BranchName

			httpResp, err = importPipelineFromGit(ctx, c, pipeline_import_request_body, org_id, project_id, pipeline_id)
		} else {
			pipeline, diags := buildCreatePipeline(d)
			if diags != nil {
				return diags
			}
			if pipeline.GitDetails != nil {
				base_branch = optional.NewString(pipeline.GitDetails.BaseBranch)
				store_type = optional.NewString(pipeline.GitDetails.StoreType)
				commit_message = optional.NewString(pipeline.GitDetails.CommitMessage)
				connector_ref = optional.NewString(pipeline.GitDetails.ConnectorRef)
				branch_name = pipeline.GitDetails.BranchName
			}

			pipeline_id = pipeline.Identifier
			httpResp, err = createPipeline(ctx, c, pipeline, org_id, project_id)
		}
	} else {
		pipeline := buildUpdatePipeline(d)
		store_type = helpers.BuildField(d, "git_details.0.store_type")
		connector_ref = helpers.BuildField(d, "git_details.0.connector_ref")
		pipeline_id = pipeline.Identifier

		// Check if git details have changed using `d.HasChange` to compare the old and new values.
		connector_ref_changed := d.HasChange("git_details.0.connector_ref")
		filepath_changed := d.HasChange("git_details.0.file_path")
		reponame_changed := d.HasChange("git_details.0.repo_name")

		// If any of the Git-related fields have changed, we set the flag.
		shouldUpdateGitDetails := connector_ref_changed || filepath_changed || reponame_changed

		if pipeline.GitDetails != nil {
			base_branch = optional.NewString(pipeline.GitDetails.BaseBranch)
			branch_name = pipeline.GitDetails.BranchName
			commit_message = optional.NewString(pipeline.GitDetails.CommitMessage)
			httpResp, err = updatePipelineGitMetadata(ctx, c, pipeline, org_id, project_id, pipeline_id)
			if err != nil {
				return helpers.HandleApiError(err, d, httpResp)
			}
		}
		httpResp, err = updatePipeline(ctx, c, pipeline, org_id, project_id, id)

		if err == nil && shouldUpdateGitDetails {
			if project_id != "" {
				resourcePipelineEditGitDetials(ctx, d, meta)
			} else {
				// The v0 edit-git-details API needs a project. Account and org
				// pipelines use the v1 git-metadata API instead.
				httpResp, err = updatePipelineGitMetadata(ctx, c, nextgen.GitMetadataUpdateRequestBody{
					ConnectorRef: d.Get("git_details.0.connector_ref").(string),
					RepoName:     d.Get("git_details.0.repo_name").(string),
					FilePath:     d.Get("git_details.0.file_path").(string),
				}, org_id, project_id, pipeline_id)
			}
		}
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	// The create/update methods don't return the yaml in the response, so we need to query for it again.
	resp, httpResp, err := getPipeline(ctx, c, org_id, project_id, pipeline_id, pipelineGetOpts{BranchName: optional.NewString(branch_name)})
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	readPipeline(d, resp, org_id, project_id, template_applied, store_type, base_branch, commit_message, connector_ref)

	return nil
}

func resourcePipelineEditGitDetials(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetPlatformClientWithContext(ctx)

	id := d.Id()
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	gitDetails := &pipeline_go_sdk.PipelinesApiEditGitDetailsOpts{
		ConnectorRef: helpers.BuildField(d, "git_details.0.connector_ref"),
		RepoName:     helpers.BuildField(d, "git_details.0.repo_name"),
		FilePath:     helpers.BuildField(d, "git_details.0.file_path"),
	}
	resp, httpResp, err := c.PipelinesApi.EditGitDetialsForPipeline(ctx, c.AccountId, org_id, project_id, id, gitDetails)

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	d.SetId(resp.Data.Identifier)
	d.Set("identifier", resp.Data.Identifier)

	return nil
}

func createImportFromGitRequest(d *schema.ResourceData) *nextgen.PipelineImportRequestBody {

	pipeline_git_import_info := &nextgen.GitImportInfo{}
	if attr, ok := d.GetOk("git_import_info"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		if attr, ok := config["branch_name"]; ok {
			pipeline_git_import_info.BranchName = attr.(string)
		}
		if attr, ok := config["file_path"]; ok {
			pipeline_git_import_info.FilePath = attr.(string)
		}
		if attr, ok := config["connector_ref"]; ok {
			pipeline_git_import_info.ConnectorRef = attr.(string)
		}
		if attr, ok := config["repo_name"]; ok {
			pipeline_git_import_info.RepoName = attr.(string)
		}
		if attr, ok := config["is_force_import"]; ok {
			pipeline_git_import_info.IsForceImport = attr.(bool)
		}
	}

	pipeline_import_request := &nextgen.PipelineImportRequestDto{}
	if attr, ok := d.GetOk("pipeline_import_request"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		if attr, ok := config["pipeline_name"]; ok {
			pipeline_import_request.PipelineName = attr.(string)
		}
		if attr, ok := config["pipeline_description"]; ok {
			pipeline_import_request.PipelineDescription = attr.(string)
		}
	}

	pipeline_import_request_body := &nextgen.PipelineImportRequestBody{}
	pipeline_import_request_body.GitImportInfo = pipeline_git_import_info
	pipeline_import_request_body.PipelineImportRequest = pipeline_import_request

	return pipeline_import_request_body
}

func resourcePipelineDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	id := d.Get("identifier").(string)
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)

	httpResp, err := deletePipeline(ctx, c, org_id, project_id, id)
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	return nil
}

func buildCreatePipeline(d *schema.ResourceData) (nextgen.PipelineCreateRequestBody, diag.Diagnostics) {
	pipeline := nextgen.PipelineCreateRequestBody{
		Identifier:   d.Get("identifier").(string),
		Name:         d.Get("name").(string),
		Description:  d.Get("description").(string),
		Tags:         helpers.ExpandPipelineTags(d.Get("tags").(*schema.Set).List()),
		PipelineYaml: d.Get("yaml").(string),
		Version:      pipelineYamlVersion(d),
	}

	if attr, ok := d.GetOk("git_details"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		pipeline.GitDetails = &nextgen.GitCreateDetails{}
		if attr, ok := config["branch_name"]; ok {
			pipeline.GitDetails.BranchName = attr.(string)
		}
		if attr, ok := config["file_path"]; ok {
			pipeline.GitDetails.FilePath = attr.(string)
		}
		if attr, ok := config["commit_message"]; ok {
			pipeline.GitDetails.CommitMessage = attr.(string)
		}
		if attr, ok := config["base_branch"]; ok {
			pipeline.GitDetails.BaseBranch = attr.(string)
		}
		if attr, ok := config["connector_ref"]; ok {
			pipeline.GitDetails.ConnectorRef = attr.(string)
		}

		if attr, ok := config["store_type"]; ok && attr != nil {
			v, ok := attr.(string)
			if !ok || v == "" {
				return pipeline, diag.Errorf("store_type must be set when git_details is provided")
			}
			pipeline.GitDetails.StoreType = v
		} else {
			return pipeline, diag.Errorf("store_type must be set when git_details is provided")
		}

		if attr, ok := config["repo_name"]; ok {
			pipeline.GitDetails.RepoName = attr.(string)
		}
		if attr, ok := config["is_harness_code_repo"]; ok {
			pipeline.GitDetails.IsHarnessCodeRepo = attr.(bool)
		}

	} else { // When git experience setting is empty on Harness UI & git_details block if nil set store type as INLINE else server throws NullPointerException
		pipeline.GitDetails = &nextgen.GitCreateDetails{}
		pipeline.GitDetails.StoreType = "INLINE"
	}

	return pipeline, nil
}

func buildUpdatePipeline(d *schema.ResourceData) nextgen.PipelineUpdateRequestBody {
	pipeline := nextgen.PipelineUpdateRequestBody{
		Identifier:   d.Get("identifier").(string),
		Name:         d.Get("name").(string),
		Description:  d.Get("description").(string),
		Tags:         helpers.ExpandPipelineTags(d.Get("tags").(*schema.Set).List()),
		PipelineYaml: d.Get("yaml").(string),
		Version:      pipelineYamlVersion(d),
	}

	if attr, ok := d.GetOk("git_details"); ok {
		configs := attr.([]interface{})
		if len(configs) > 0 {
			config := configs[0].(map[string]interface{})

			pipeline.GitDetails = &nextgen.GitUpdateDetails{}

			if attr, ok := config["branch_name"]; ok {
				pipeline.GitDetails.BranchName = attr.(string)
			}
			if attr, ok := config["commit_message"]; ok {
				pipeline.GitDetails.CommitMessage = attr.(string)
			}
			if attr, ok := config["base_branch"]; ok {
				pipeline.GitDetails.BaseBranch = attr.(string)
			}
			if attr, ok := config["last_object_id"]; ok {
				pipeline.GitDetails.LastObjectId = attr.(string)
			}
			if attr, ok := config["last_commit_id"]; ok {
				pipeline.GitDetails.LastCommitId = attr.(string)
			}
			if attr, ok := config["is_harness_code_repo"]; ok {
				pipeline.GitDetails.IsHarnessCodeRepo = attr.(bool)
			}
		}
	}
	return pipeline
}

// pipelineYamlVersion is the request version. Schema default is "0"; an empty
// value is treated the same so create and update always send version.
// The data source schema has no yaml_version, so a missing value is not a string.
func pipelineYamlVersion(d *schema.ResourceData) string {
	version, ok := d.Get("yaml_version").(string)
	if !ok || version == "" {
		return "0"
	}
	return version
}

// Read response from API out to the stored identifiers
func readPipeline(d *schema.ResourceData, pipeline nextgen.PipelineGetResponseBody, org_id string, project_id string, template_applied bool, store_type optional.String, base_branch optional.String, commit_message optional.String, connector_ref optional.String) {
	d.SetId(pipeline.Identifier)
	d.Set("identifier", pipeline.Identifier)
	d.Set("name", pipeline.Name)
	d.Set("org_id", org_id)
	d.Set("project_id", project_id)
	d.Set("tags", helpers.FlattenTags(pipeline.Tags))
	d.Set("yaml", pipeline.PipelineYaml)
	// yaml_version exists only on the resource. The data source shares this read
	// path, and d.Get returns nil there.
	if _, ok := d.Get("yaml_version").(string); ok {
		d.Set("yaml_version", pipelineYamlVersion(d))
	}
	d.Set("description", pipeline.Description)
	d.Set("template_applied_pipeline_yaml", pipeline.TemplateAppliedPipelineYaml)
	d.Set("template_applied", template_applied)
	// Top-level store_type from the get API (INLINE entities have no git_details).
	// Do not infer REMOTE when the field is absent (older servers).
	if pipeline.StoreType != "" {
		d.Set("store_type", pipeline.StoreType)
	}
	if pipeline.GitDetails != nil {
		d.Set("git_details", []interface{}{readGitDetails(pipeline, store_type, base_branch, commit_message, connector_ref)})
	}
}

func readGitDetails(pipeline nextgen.PipelineGetResponseBody, store_type optional.String, base_branch optional.String, commit_message optional.String, connector_ref optional.String) map[string]interface{} {
	git_details := map[string]interface{}{
		"branch_name":    pipeline.GitDetails.BranchName,
		"file_path":      pipeline.GitDetails.FilePath,
		"repo_name":      pipeline.GitDetails.RepoName,
		"last_commit_id": pipeline.GitDetails.CommitId,
		"last_object_id": pipeline.GitDetails.ObjectId,
	}
	// Prefer configured git_details.store_type on the resource. Otherwise mirror the
	// top-level API store_type into the nested attribute so existing references to
	// git_details.0.store_type keep working on upgrade.
	if store_type.IsSet() {
		git_details["store_type"] = store_type.Value()
	} else if pipeline.StoreType != "" {
		git_details["store_type"] = pipeline.StoreType
	}
	if base_branch.IsSet() {
		git_details["base_branch"] = base_branch.Value()
	}
	if commit_message.IsSet() {
		git_details["commit_message"] = commit_message.Value()
	}

	connectorRef := connector_ref.Value()
	if connectorRef == "" {
		connectorRef = pipeline.GitDetails.ConnectorRef
	}
	if connectorRef != "" {
		git_details["connector_ref"] = connectorRef
	}
	// An empty connector is Harness Code. The API omits is_harness_code_repo, which reads as false.
	isHarnessCodeRepo := pipeline.GitDetails.IsHarnessCodeRepo
	if connectorRef == "" && !isHarnessCodeRepo {
		isHarnessCodeRepo = true
	}
	git_details["is_harness_code_repo"] = isHarnessCodeRepo
	return git_details
}
