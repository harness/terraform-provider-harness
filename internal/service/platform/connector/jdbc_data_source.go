package connector

import (
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DatasourceConnectorJDBC() *schema.Resource {
	resource := &schema.Resource{
		Description: "Data source for retrieving a Harness JDBC Connector.",
		ReadContext: resourceConnectorJDBCRead,

		Schema: map[string]*schema.Schema{
			"url": {
				Description: "The URL of the database server.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"delegate_selectors": {
				Description: "Tags to filter delegates for connection.",
				Type:        schema.TypeSet,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
			"inputs": {
				Description: "Inputs that the URL can reference as `<+dbInstanceInputs.<name>>`.",
				Type:        schema.TypeSet,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Description: "Name of the input, referenced in the URL as `<+dbInstanceInputs.<name>>`.",
							Type:        schema.TypeString,
							Computed:    true,
						},
						"type": {
							Description: "Type of the input.",
							Type:        schema.TypeString,
							Computed:    true,
						},
						"default": {
							Description: "Default value used when a database instance does not set this input.",
							Type:        schema.TypeString,
							Computed:    true,
						},
					},
				},
			},
			"credentials": {
				Description: "The credentials to use for the database server.",
				Type:        schema.TypeList,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"auth_type": {
							Description: "Authentication types for JDBC connector",
							Type:        schema.TypeString,
							Computed:    true,
						},
						"username": {
							Description: "The username to use for the database server.",
							Type:        schema.TypeString,
							Computed:    true,
						},
						"username_ref": {
							Description: "The reference to the Harness secret containing the username to use for the database server." + secret_ref_text,
							Type:        schema.TypeString,
							Computed:    true,
						},
						"password_ref": {
							Description: "The reference to the Harness secret containing the password to use for the database server." + secret_ref_text,
							Type:        schema.TypeString,
							Computed:    true,
						},
						"username_password": {
							Description: "Authenticate using username password.",
							Type:        schema.TypeList,
							Computed:    true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"username": {
										Description: "Username to use for authentication.",
										Type:        schema.TypeString,
										Computed:    true,
									},
									"username_ref": {
										Description: "Reference to a secret containing the username to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
									"password_ref": {
										Description: "Reference to a secret containing the password to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
								},
							},
						},
						"service_account": {
							Description: "Authenticate using service account.",
							Type:        schema.TypeList,
							Computed:    true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"token_ref": {
										Description: "Reference to a secret containing the token to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
								},
							},
						},
						"key_pair": {
							Description: "Authenticate using key pair.",
							Type:        schema.TypeList,
							Computed:    true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"username": {
										Description: "Username to use for authentication.",
										Type:        schema.TypeString,
										Computed:    true,
									},
									"username_ref": {
										Description: "Reference to a secret containing the username to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
									"private_key_file_ref": {
										Description: "Reference to a secret containing the private key file to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
									"private_key_passphrase_ref": {
										Description: "Reference to a secret containing the passphrase for the private key file." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
								},
							},
						},
						"inherit_from_delegate": {
							Description: "Authenticate using credentials inherited from the Harness delegate runtime identity.",
							Type:        schema.TypeList,
							Computed:    true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"username": {
										Description: "Username to use for authentication.",
										Type:        schema.TypeString,
										Computed:    true,
									},
									"username_ref": {
										Description: "Reference to a secret containing the username to use for authentication." + secret_ref_text,
										Type:        schema.TypeString,
										Computed:    true,
									},
								},
							},
						},
						"oidc": {
							Description: "Authenticate using OIDC.",
							Type:        schema.TypeList,
							Computed:    true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"provider_type": {
										Description: "The OIDC provider type.",
										Type:        schema.TypeString,
										Computed:    true,
									},
									"gcp_oidc": {
										Description: "GCP OIDC configuration.",
										Type:        schema.TypeList,
										Computed:    true,
										Elem: &schema.Resource{
											Schema: map[string]*schema.Schema{
												"project_number": {
													Description: "The GCP project number (numeric).",
													Type:        schema.TypeString,
													Computed:    true,
												},
												"workload_pool_id": {
													Description: "The Workload Identity Pool ID.",
													Type:        schema.TypeString,
													Computed:    true,
												},
												"provider_id": {
													Description: "The OIDC Provider ID within the pool.",
													Type:        schema.TypeString,
													Computed:    true,
												},
												"service_account_email": {
													Description: "The GCP Service Account email for impersonation.",
													Type:        schema.TypeString,
													Computed:    true,
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	helpers.SetMultiLevelDatasourceSchemaIdentifierRequired(resource.Schema)

	return resource
}
