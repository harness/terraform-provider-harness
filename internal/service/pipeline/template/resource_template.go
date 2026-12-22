package template

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/antihax/optional"
	"github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"gopkg.in/yaml.v3"
)

func ResourceTemplate() *schema.Resource {
	resource := &schema.Resource{
		Description: "Resource for creating a Template. Description field is deprecated",

		ReadContext:   resourceTemplateRead,
		UpdateContext: resourceTemplateCreateOrUpdate,
		DeleteContext: resourceTemplateDelete,
		CreateContext: resourceTemplateCreateOrUpdate,
		Importer:      helpers.MultiLevelTemplateImporter,
		CustomizeDiff: validateIdentifierMatchesYaml,

		Schema: map[string]*schema.Schema{
			"template_yaml": {
				Description: "Yaml for creating new Template." + helpers.Descriptions.YamlText.String(),
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
			},
			"version": {
				Description: "Version Label for Template.",
				Type:        schema.TypeString,
				Required:    true,
			},
			"is_stable": {
				Description: "True if given version for template to be set as stable.",
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
			},
			"comments": {
				Description: "Specify comment with respect to changes.",
				Type:        schema.TypeString,
				Optional:    true,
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
							Description:  "Specifies whether the Entity is to be stored in Git or not. Possible values: INLINE, REMOTE. Important: If your Harness account has the default store type configured as REMOTE (via account-level Git Experience settings), you must explicitly set this field to INLINE within a git_details block to create inline templates. Omitting git_details or this field will cause the server to apply the account default (REMOTE), which will fail unless all required remote Git fields are also provided.",
							Type:         schema.TypeString,
							Optional:     true,
							Computed:     true,
							ValidateFunc: validation.StringInSlice([]string{"INLINE", "REMOTE"}, false),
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
					},
				},
			},
			"force_delete": {
				Description: "Enable this flag for force deletion of template. It will delete the Harness entity even if your pipelines or other entities reference it",
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
			},
			"identifier": {
				Description: "Unique identifier of the resource",
				Type:        schema.TypeString,
				Required:    true,
			},
			"name": {
				Description: "Name of the Variable",
				Type:        schema.TypeString,
				Required:    true,
			},
			"description": {
				Description: "Description of the entity. Description field is deprecated",
				Type:        schema.TypeString,
				Optional:    true,
				Deprecated:  "description field is deprecated",
			},
			"org_id": {
				Description: "Organization Identifier for the Entity",
				Type:        schema.TypeString,
				Optional:    true,
			},
			"project_id": {
				Description: "Project Identifier for the Entity",
				Type:        schema.TypeString,
				Optional:    true,
			},
			"tags": {
				Description: "Tags to associate with the resource.",
				Type:        schema.TypeSet,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Optional: true,
			},
			"import_from_git": {
				Description: "Flag to set if importing from Git. When true, git details must be provided in git_import_details (not git_details).",
				Type:        schema.TypeBool,
				Optional:    true,
			},
			"git_import_details": {
				Description: "Contains Git Information for importing entities from Git. Required when import_from_git is true. Values in git_details are ignored for import.",
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"branch_name": {
							Description: "Name of the branch. Required when import_from_git is true.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"file_path": {
							Description: "File path of the Entity in the repository. Required when import_from_git is true.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"connector_ref": {
							Description: "Identifier of the Harness Connector used for importing entity from Git. Required when import_from_git is true." + helpers.Descriptions.ConnectorRefText.String(),
							Type:        schema.TypeString,
							Optional:    true,
						},
						"repo_name": {
							Description: "Name of the repository. Required when import_from_git is true.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"is_force_import": {
							Description: "",
							Type:        schema.TypeBool,
							Optional:    true,
						},
					},
				},
			},
			"template_import_request": {
				Description: "Contains parameters for importing template.",
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"template_name": {
							Description: "Name of the template.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"template_version": {
							Description: "Version of the template.",
							Type:        schema.TypeString,
							Optional:    true,
						},
						"template_description": {
							Description: "Description of the template.",
							Type:        schema.TypeString,
							Optional:    true,
						},
					},
				},
			},
		},
	}

	return resource
}

func resourceTemplateRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	template_id := d.Id()
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	var comments = helpers.BuildField(d, "comments")
	var store_type = helpers.BuildField(d, "git_details.0.store_type")
	var base_branch = helpers.BuildField(d, "git_details.0.base_branch")
	var commit_message = helpers.BuildField(d, "git_details.0.commit_message")
	var connector_ref = helpers.BuildField(d, "git_details.0.connector_ref")
	var branch_name optional.String
	branch_name = helpers.BuildField(d, "git_details.0.branch_name")
	version := d.Get("version").(string)

	var err error
	var resp nextgen.TemplateWithInputsResponse
	var httpResp *http.Response

	if project_id != "" {
		if version == "" {
			resp, httpResp, err = c.ProjectTemplateApi.GetTemplateStableProject(ctx, org_id, project_id, template_id, &nextgen.ProjectTemplateApiGetTemplateStableProjectOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name})
		} else {
			resp, httpResp, err = c.ProjectTemplateApi.GetTemplateProject(ctx, project_id, template_id, org_id, version, &nextgen.ProjectTemplateApiGetTemplateProjectOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name})
		}
	} else if org_id != "" && project_id == "" {
		if version == "" {
			resp, httpResp, err = c.OrgTemplateApi.GetTemplateStableOrg(ctx, org_id, template_id, &nextgen.OrgTemplateApiGetTemplateStableOrgOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name,
			})
		} else {
			resp, httpResp, err = c.OrgTemplateApi.GetTemplateOrg(ctx, template_id, org_id, version, &nextgen.OrgTemplateApiGetTemplateOrgOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name,
			})
		}
	} else {
		if version == "" {
			resp, httpResp, err = c.AccountTemplateApi.GetTemplateStableAcc(ctx, template_id, &nextgen.AccountTemplateApiGetTemplateStableAccOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name,
			})
		} else {
			resp, httpResp, err = c.AccountTemplateApi.GetTemplateAcc(ctx, template_id, version, &nextgen.AccountTemplateApiGetTemplateAccOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     branch_name,
			})
		}
	}

	if httpResp.StatusCode == 404 {
		d.SetId("")
		d.MarkNewResource()
		return nil
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	readTemplate(d, resp, comments.Value(), store_type, base_branch, commit_message, connector_ref)

	return nil
}

func resourceTemplateCreateOrUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	var err error
	var template_id string
	var branch_name string
	var store_type optional.String
	var base_branch optional.String
	var commit_message optional.String
	var connector_ref optional.String
	var resp nextgen.TemplateResponse
	var httpResp *http.Response
	var gitDetailsToUpdate *nextgen.GitUpdateDetails1
	id := d.Id()
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	comments := d.Get("comments").(string)
	version := d.Get("version").(string)
	template_yaml := d.Get("template_yaml").(string)
	is_stable := d.Get("is_stable").(bool)

	if attr, ok := d.GetOk("git_import_details"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		if attr, ok := config["branch_name"]; ok {
			branch_name = attr.(string)
		}
	}

	if id == "" {

		if d.Get("import_from_git").(bool) {
			if diags := validateGitImportDetailsForTemplates(d); diags.HasError() {
				return diags
			}

			template_id = d.Get("identifier").(string)
			template_import_request_body := createImportFromGitRequestForTemplates(d)

			if project_id != "" {
				_, httpResp, err = c.ProjectTemplateApi.ImportProjectTemplatesFromGit(ctx, org_id, project_id, template_id,
					&nextgen.TemplatesApiImportProjectTemplatesFromGitOpts{
						Body:           optional.NewInterface(template_import_request_body),
						HarnessAccount: optional.NewString(c.AccountId)})
			} else if org_id != "" && project_id == "" {
				_, httpResp, err = c.OrgTemplateApi.ImportOrgTemplatesFromGit(ctx, org_id, template_id,
					&nextgen.TemplatesApiImportOrgTemplatesFromGitOpts{
						Body:           optional.NewInterface(template_import_request_body),
						HarnessAccount: optional.NewString(c.AccountId)})
			} else {
				_, httpResp, err = c.AccountTemplateApi.ImportAccountLevelTemplatesFromGit(ctx, template_id,
					&nextgen.TemplatesApiImportTemplateFromGitOpts{
						Body:           optional.NewInterface(template_import_request_body),
						HarnessAccount: optional.NewString(c.AccountId)})
			}

		} else {
			template := buildCreateTemplate(d)
			if template.GitDetails != nil {
				base_branch = optional.NewString(template.GitDetails.BaseBranch)
				store_type = optional.NewString(template.GitDetails.StoreType)
				commit_message = optional.NewString(template.GitDetails.CommitMessage)
				connector_ref = optional.NewString(template.GitDetails.ConnectorRef)
				branch_name = template.GitDetails.BranchName
			}
			if project_id != "" {
				resp, httpResp, err = c.ProjectTemplateApi.CreateTemplatesProject(ctx, org_id, project_id, &nextgen.ProjectTemplateApiCreateTemplatesProjectOpts{
					Body:           optional.NewInterface(template),
					HarnessAccount: optional.NewString(c.AccountId),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			} else if org_id != "" && project_id == "" {
				resp, httpResp, err = c.OrgTemplateApi.CreateTemplatesOrg(ctx, org_id, &nextgen.OrgTemplateApiCreateTemplatesOrgOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			} else {
				resp, httpResp, err = c.AccountTemplateApi.CreateTemplatesAcc(ctx, &nextgen.AccountTemplateApiCreateTemplatesAccOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			}
		}
	} else {
		template := buildUpdateTemplate(d)
		if template.GitDetails != nil {
			base_branch = optional.NewString(template.GitDetails.BaseBranch)
			branch_name = template.GitDetails.BranchName
			store_type = optional.NewString(template.GitDetails.StoreType)
			commit_message = optional.NewString(template.GitDetails.CommitMessage)
			connector_ref = optional.NewString(template.GitDetails.ConnectorRef)
		}

		template_id = id

		if (d.HasChange("template_yaml") || d.HasChange("comments") || d.HasChange("git_details")) && template_yaml != "" {
			if project_id != "" {
				resp, httpResp, err = c.ProjectTemplateApi.UpdateTemplateProject(ctx, project_id, id, org_id, version, &nextgen.ProjectTemplateApiUpdateTemplateProjectOpts{
					Body:           optional.NewInterface(template),
					HarnessAccount: optional.NewString(c.AccountId),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			} else if org_id != "" && project_id == "" {
				resp, httpResp, err = c.OrgTemplateApi.UpdateTemplateOrg(ctx, id, org_id, version, &nextgen.OrgTemplateApiUpdateTemplateOrgOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			} else {
				resp, httpResp, err = c.AccountTemplateApi.UpdateTemplateAcc(ctx, id, version, &nextgen.AccountTemplateApiUpdateTemplateAccOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
				if resp.Identifier != "" {
					template_id = resp.Identifier
				} else {
					template_id = resp.Slug
				}
			}
			if err != nil {
				return helpers.HandleApiError(err, d, httpResp)
			}
		}

		if template.GitDetails != nil && template.GitDetails.StoreType == "REMOTE" && d.HasChange("git_details.0.connector_ref") {
			gitDetailsToUpdate = template.GitDetails
		}

		// Templates created with import_from_git carry their Git settings in git_import_details, not git_details,
		// so the git_details check above never fires for them.
		if gitDetailsToUpdate == nil {
			gitDetailsToUpdate = importedTemplateGitDetailsToUpdate(d)
		}

		if is_stable == true {
			if project_id != "" {
				_, httpResp, err = c.ProjectTemplateApi.UpdateTemplateStableProject(ctx, org_id, project_id, id, version, &nextgen.ProjectTemplateApiUpdateTemplateStableProjectOpts{
					Body:           optional.NewInterface(template),
					HarnessAccount: optional.NewString(c.AccountId),
				})
			} else if org_id != "" && project_id == "" {
				_, httpResp, err = c.OrgTemplateApi.UpdateTemplateStableOrg(ctx, org_id, id, version, &nextgen.OrgTemplateApiUpdateTemplateStableOrgOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
			} else {
				_, httpResp, err = c.AccountTemplateApi.UpdateTemplateStableAcc(ctx, id, version, &nextgen.AccountTemplateApiUpdateTemplateStableAccOpts{
					HarnessAccount: optional.NewString(c.AccountId),
					Body:           optional.NewInterface(template),
				})
			}
		}
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	if isOPADeniedResponse(template_id, resp) {
		denyMessages := formatOPADenyMessages(resp)
		if denyMessages != "" {
			return diag.Errorf("template operation denied by OPA policy: %s", denyMessages)
		}
		return diag.Errorf("template operation failed: template ID is empty, check for OPA policy denials. " +
			"Run with TF_LOG=DEBUG to see the governance_metadata in the API response, " +
			"or view deny details in the Harness UI under Governance > Policy Evaluations.")
	}

	if gitDetailsToUpdate != nil {
		if diags := updateTemplateGitMetadata(ctx, c, d, gitDetailsToUpdate); diags.HasError() {
			d.Partial(true)
			return diags
		}
	}

	var respGet nextgen.TemplateWithInputsResponse

	if project_id != "" {
		if version == "" {
			respGet, httpResp, err = c.ProjectTemplateApi.GetTemplateStableProject(ctx, org_id, project_id, template_id, &nextgen.ProjectTemplateApiGetTemplateStableProjectOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name)})
		} else {
			respGet, httpResp, err = c.ProjectTemplateApi.GetTemplateProject(ctx, project_id, template_id, org_id, version, &nextgen.ProjectTemplateApiGetTemplateProjectOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name)})
		}
	} else if org_id != "" && project_id == "" {
		if version == "" {
			respGet, httpResp, err = c.OrgTemplateApi.GetTemplateStableOrg(ctx, org_id, template_id, &nextgen.OrgTemplateApiGetTemplateStableOrgOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name),
			})
		} else {
			respGet, httpResp, err = c.OrgTemplateApi.GetTemplateOrg(ctx, template_id, org_id, version, &nextgen.OrgTemplateApiGetTemplateOrgOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name),
			})
		}
	} else {
		if version == "" {
			respGet, httpResp, err = c.AccountTemplateApi.GetTemplateStableAcc(ctx, template_id, &nextgen.AccountTemplateApiGetTemplateStableAccOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name),
			})
		} else {
			respGet, httpResp, err = c.AccountTemplateApi.GetTemplateAcc(ctx, template_id, version, &nextgen.AccountTemplateApiGetTemplateAccOpts{
				HarnessAccount: optional.NewString(c.AccountId),
				BranchName:     optional.NewString(branch_name),
			})
		}
	}

	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	readTemplate(d, respGet, comments, store_type, base_branch, commit_message, connector_ref)

	return nil
}

func updateTemplateGitMetadata(ctx context.Context, c *nextgen.APIClient, d *schema.ResourceData, gitDetails *nextgen.GitUpdateDetails1) diag.Diagnostics {
	requestBody := []nextgen.TemplateUpdateGitMetadataRequest{{
		Version: d.Get("version").(string),
		GitDetails: &nextgen.GitDetailsMetadata{
			FilePath:     gitDetails.FilePath,
			RepoName:     gitDetails.RepoName,
			ConnectorRef: gitDetails.ConnectorRef,
		},
	}}

	var httpResp *http.Response
	var err error
	if projectID := d.Get("project_id").(string); projectID != "" {
		_, httpResp, err = c.ProjectTemplateApi.UpdateGitMetadataDetailsProject(ctx, d.Id(), d.Get("org_id").(string), projectID, &nextgen.ProjectTemplateApiUpdateGitMetadataDetailsProjectOpts{
			Body:           optional.NewInterface(requestBody),
			HarnessAccount: optional.NewString(c.AccountId),
		})
	} else if orgID := d.Get("org_id").(string); orgID != "" {
		_, httpResp, err = c.OrgTemplateApi.UpdateGitMetadataDetailsOrg(ctx, d.Id(), orgID, &nextgen.OrgTemplateApiUpdateGitMetadataDetailsOrgOpts{
			Body:           optional.NewInterface(requestBody),
			HarnessAccount: optional.NewString(c.AccountId),
		})
	} else {
		_, httpResp, err = c.AccountTemplateApi.UpdateGitMetadataDetails(ctx, d.Id(), &nextgen.AccountTemplateApiUpdateGitMetadataDetailsOpts{
			Body:           optional.NewInterface(requestBody),
			HarnessAccount: optional.NewString(c.AccountId),
		})
	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	return nil
}

// importedTemplateGitDetailsToUpdate returns the Git metadata to push for a template created via import_from_git when
// git_import_details.connector_ref has changed, or nil when there is nothing to update.
func importedTemplateGitDetailsToUpdate(d *schema.ResourceData) *nextgen.GitUpdateDetails1 {
	if !d.Get("import_from_git").(bool) || !d.HasChange("git_import_details.0.connector_ref") {
		return nil
	}
	return &nextgen.GitUpdateDetails1{
		ConnectorRef: d.Get("git_import_details.0.connector_ref").(string),
		RepoName:     d.Get("git_import_details.0.repo_name").(string),
		FilePath:     d.Get("git_import_details.0.file_path").(string),
	}
}

func validateGitImportDetailsForTemplates(d *schema.ResourceData) diag.Diagnostics {
	attr, ok := d.GetOk("git_import_details")
	if !ok || len(attr.([]interface{})) == 0 || attr.([]interface{})[0] == nil {
		return diag.Errorf("import_from_git requires git_import_details with connector_ref, repo_name, branch_name, and file_path; git_details is ignored for import")
	}

	config := attr.([]interface{})[0].(map[string]interface{})
	requiredFields := []string{"connector_ref", "repo_name", "branch_name", "file_path"}
	var missing []string
	for _, field := range requiredFields {
		value, exists := config[field]
		if !exists || strings.TrimSpace(value.(string)) == "" {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		return diag.Errorf("import_from_git requires git_import_details.%s; git_details is ignored for import", strings.Join(missing, ", git_import_details."))
	}
	return nil
}

func createImportFromGitRequestForTemplates(d *schema.ResourceData) *nextgen.TemplatesImportRequestBody {

	template_git_import_details := &nextgen.GitImportDetails{}
	if attr, ok := d.GetOk("git_import_details"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		if attr, ok := config["branch_name"]; ok {
			template_git_import_details.BranchName = attr.(string)
		}
		if attr, ok := config["file_path"]; ok {
			template_git_import_details.FilePath = attr.(string)
		}
		if attr, ok := config["connector_ref"]; ok {
			template_git_import_details.ConnectorRef = attr.(string)
		}
		if attr, ok := config["repo_name"]; ok {
			template_git_import_details.RepoName = attr.(string)
		}
		if attr, ok := config["is_force_import"]; ok {
			template_git_import_details.IsForceImport = attr.(bool)
		}
	}

	template_import_request := &nextgen.TemplatesImportRequestDto{}
	if attr, ok := d.GetOk("template_import_request"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		if attr, ok := config["template_name"]; ok {
			template_import_request.TemplateName = attr.(string)
		}
		if attr, ok := config["template_version"]; ok {
			template_import_request.TemplateVersion = attr.(string)
		}
		if attr, ok := config["template_description"]; ok {
			template_import_request.TemplateDescription = attr.(string)
		}

	}

	template_import_request_body := &nextgen.TemplatesImportRequestBody{}
	template_import_request_body.GitImportDetails = template_git_import_details
	template_import_request_body.TemplatesImportRequest = template_import_request

	return template_import_request_body
}

func resourceTemplateDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	c, ctx := meta.(*internal.Session).GetClientWithContext(ctx)

	id := d.Get("identifier").(string)
	org_id := d.Get("org_id").(string)
	project_id := d.Get("project_id").(string)
	version := d.Get("version").(string)
	var httpResp *http.Response
	var err error
	log.Printf("[DEBUG] Deleting template with identifier %s and version %s", id, version)

	if project_id != "" {
		httpResp, err = c.ProjectTemplateApi.DeleteTemplateProject(ctx, project_id, id, org_id, version, &nextgen.ProjectTemplateApiDeleteTemplateProjectOpts{
			HarnessAccount: optional.NewString(c.AccountId),
			Comments:       helpers.BuildField(d, "comments"),
			ForceDelete:    helpers.BuildFieldBool(d, "force_delete"),
		})
	} else if org_id != "" && project_id == "" {
		httpResp, err = c.OrgTemplateApi.DeleteTemplateOrg(ctx, id, org_id, version, &nextgen.OrgTemplateApiDeleteTemplateOrgOpts{
			HarnessAccount: optional.NewString(c.AccountId),
			Comments:       helpers.BuildField(d, "comments"),
			ForceDelete:    helpers.BuildFieldBool(d, "force_delete"),
		})
	} else {
		httpResp, err = c.AccountTemplateApi.DeleteTemplateAcc(ctx, id, version, &nextgen.AccountTemplateApiDeleteTemplateAccOpts{
			HarnessAccount: optional.NewString(c.AccountId),
			Comments:       helpers.BuildField(d, "comments"),
			ForceDelete:    helpers.BuildFieldBool(d, "force_delete"),
		})

	}
	if err != nil {
		return helpers.HandleApiError(err, d, httpResp)
	}

	return nil
}

func isOPADeniedResponse(templateID string, resp nextgen.TemplateResponse) bool {
	if resp.GovernanceMetadata != nil && resp.GovernanceMetadata.Deny {
		return true
	}
	return false
}

func formatOPADenyMessages(resp nextgen.TemplateResponse) string {
	if resp.GovernanceMetadata == nil {
		return ""
	}
	var messages []string
	for _, detail := range resp.GovernanceMetadata.Details {
		for _, policy := range detail.PolicyMetadata {
			if strings.EqualFold(policy.Status, "error") {
				for _, msg := range policy.DenyMessages {
					messages = append(messages, fmt.Sprintf("[%s] %s", policy.PolicyName, msg))
				}
			}
		}
	}
	if len(messages) > 0 {
		return strings.Join(messages, "; ")
	}
	return ""
}

func buildUpdateTemplate(d *schema.ResourceData) nextgen.TemplateUpdateRequestBody {
	template := nextgen.TemplateUpdateRequestBody{
		TemplateYaml: d.Get("template_yaml").(string),
		Comments:     d.Get("comments").(string),
	}

	if attr, ok := d.GetOk("git_details"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})

		if attr, ok := config["store_type"]; ok {
			if attr != "" {
				template.GitDetails = &nextgen.GitUpdateDetails1{}

				if attr, ok := config["branch_name"]; ok {
					template.GitDetails.BranchName = attr.(string)
				}

				if attr, ok := config["file_path"]; ok {
					template.GitDetails.FilePath = attr.(string)
				}

				if attr, ok := config["last_object_id"]; ok {
					template.GitDetails.LastObjectId = attr.(string)
				}

				if attr, ok := config["commit_message"]; ok {
					template.GitDetails.CommitMessage = attr.(string)
				}

				if attr, ok := config["base_branch"]; ok {
					template.GitDetails.BaseBranch = attr.(string)
				}

				if attr, ok := config["connector_ref"]; ok {
					template.GitDetails.ConnectorRef = attr.(string)
				}

				if attr, ok := config["store_type"]; ok {
					template.GitDetails.StoreType = attr.(string)
				}

				if attr, ok := config["repo_name"]; ok {
					template.GitDetails.RepoName = attr.(string)
				}
			}
		}
	}

	return template
}

func buildCreateTemplate(d *schema.ResourceData) nextgen.TemplateCreateRequestBody {
	template := nextgen.TemplateCreateRequestBody{
		TemplateYaml: d.Get("template_yaml").(string),
		IsStable:     d.Get("is_stable").(bool),
		Comments:     d.Get("comments").(string),
	}

	if attr, ok := d.GetOk("git_details"); ok {
		config := attr.([]interface{})[0].(map[string]interface{})
		template.GitDetails = &nextgen.GitCreateDetails1{}

		if attr, ok := config["branch_name"]; ok {
			template.GitDetails.BranchName = attr.(string)
		}

		if attr, ok := config["file_path"]; ok {
			template.GitDetails.FilePath = attr.(string)
		}

		if attr, ok := config["commit_message"]; ok {
			template.GitDetails.CommitMessage = attr.(string)
		}

		if attr, ok := config["base_branch"]; ok {
			template.GitDetails.BaseBranch = attr.(string)
		}

		if attr, ok := config["connector_ref"]; ok {
			template.GitDetails.ConnectorRef = attr.(string)
		}

		if attr, ok := config["store_type"]; ok {
			template.GitDetails.StoreType = attr.(string)
		}

		if attr, ok := config["repo_name"]; ok {
			template.GitDetails.RepoName = attr.(string)
		}

	}

	return template
}

func readTemplate(d *schema.ResourceData, template nextgen.TemplateWithInputsResponse, comments string, store_type optional.String, base_branch optional.String, commit_message optional.String, connector_ref optional.String) {
	if template.Template.Identifier != "" {
		d.SetId(template.Template.Identifier)
	} else {
		d.SetId(template.Template.Slug)
	}
	if template.Template.Identifier != "" {
		d.Set("identifier", template.Template.Identifier)
	} else {
		d.Set("identifier", template.Template.Slug)
	}
	d.Set("name", template.Template.Name)
	d.Set("org_id", template.Template.Org)
	d.Set("project_id", template.Template.Project)
	d.Set("template_yaml", template.Template.Yaml)
	d.Set("is_stable", template.Template.StableTemplate)
	d.Set("version", template.Template.VersionLabel)
	d.Set("comments", comments)
	if template.Template.GitDetails != nil {
		d.Set("git_details", []interface{}{readGitDetails(template, store_type, base_branch, commit_message, connector_ref)})
	}
}

// validateIdentifierMatchesYaml is a CustomizeDiff function that validates the identifier in the schema matches the identifier in the YAML template
// and prevents changes to the identifier once the resource is created
func validateIdentifierMatchesYaml(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
	// Prevent changes to identifier after creation
	if d.Id() != "" && d.HasChange("identifier") {
		return fmt.Errorf("the identifier cannot be changed once the template is created; you must create a new resource")
	}

	template_yaml := d.Get("template_yaml").(string)
	if template_yaml == "" {
		return nil
	}

	schemaIdentifier := d.Get("identifier").(string)

	// Parse YAML to extract the correct identifier from template.identifier
	var yamlData map[string]any
	if err := yaml.Unmarshal([]byte(template_yaml), &yamlData); err != nil {
		return fmt.Errorf("failed to parse template YAML: %w", err)
	}

	// Navigate to template.identifier in the YAML structure
	template, ok := yamlData["template"]
	if !ok {
		return fmt.Errorf("template YAML must contain a 'template' key")
	}

	templateMap, ok := template.(map[string]any)
	if !ok {
		return fmt.Errorf("template key must be a map")
	}

	yamlIdentifier, ok := templateMap["identifier"]
	if !ok {
		return fmt.Errorf("template YAML must contain 'template.identifier' field")
	}

	yamlIdentifierStr, ok := yamlIdentifier.(string)
	if !ok {
		return fmt.Errorf("template.identifier must be a string")
	}

	if yamlIdentifierStr != schemaIdentifier {
		return fmt.Errorf("identifier in schema (%s) does not match identifier in template YAML (%s)",
			schemaIdentifier, yamlIdentifierStr)
	}

	return nil
}

func readGitDetails(template nextgen.TemplateWithInputsResponse, store_type optional.String, base_branch optional.String, commit_message optional.String, connector_ref optional.String) map[string]interface{} {
	git_details := map[string]interface{}{
		"branch_name":    template.Template.GitDetails.BranchName,
		"file_path":      template.Template.GitDetails.FilePath,
		"repo_name":      template.Template.GitDetails.RepoName,
		"last_commit_id": template.Template.GitDetails.CommitId,
		"last_object_id": template.Template.GitDetails.ObjectId,
	}
	if store_type.IsSet() {
		git_details["store_type"] = store_type.Value()
	}
	if base_branch.IsSet() {
		git_details["base_branch"] = base_branch.Value()
	}
	if commit_message.IsSet() {
		git_details["commit_message"] = commit_message.Value()
	}
	if connector_ref.IsSet() {
		git_details["connector_ref"] = connector_ref.Value()
	}
	return git_details
}
