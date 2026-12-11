package workspace

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ datasource.DataSource = &workspaceSharedOutputsDataSource{}

const missingSharedStateBundleSummary = "Shared outputs are only available inside a Harness IaCM workspace stage"

const missingSharedStateBundleDetail = "The environment variable " + sharedStateBundlePathEnvironmentVariable + " is not set, so there is no shared-state bundle to read.\n\n" +
	"Harness sets it only for Terraform steps in an IaCM workspace stage. Common reasons it is missing:\n" +
	"  - Terraform is running outside such a stage (local terraform plan/apply, a Run step, or other CI).\n" +
	"  - The IaCM plugin is older than 0.312.0.\n" +
	"  - No producer workspace is currently shared with this workspace, so Harness attached no bundle.\n\n" +
	"This data source makes no Harness API call and cannot fetch outputs from here. " +
	"To run locally, see the \"Running outside an IaCM stage\" section of the data source docs."

type workspaceSharedOutputsDataSource struct{}

type workspaceSharedOutputsModel struct {
	Identifier       types.String  `tfsdk:"identifier"`
	OrgID            types.String  `tfsdk:"org_id"`
	ProjectID        types.String  `tfsdk:"project_id"`
	OutputNames      types.Set     `tfsdk:"output_names"`
	Outputs          types.Dynamic `tfsdk:"outputs"`
	SensitiveOutputs types.Dynamic `tfsdk:"sensitive_outputs"`
}

// NewWorkspaceSharedOutputsDataSource returns the data source that reads the outputs another IaCM
// workspace shares with the consuming workspace. It resolves them entirely from the stage bundle
// file the Harness IaCM plugin provides, so it makes no Harness API call and needs no credential.
func NewWorkspaceSharedOutputsDataSource() datasource.DataSource {
	return &workspaceSharedOutputsDataSource{}
}

func (d *workspaceSharedOutputsDataSource) Metadata(
	_ context.Context,
	request datasource.MetadataRequest,
	response *datasource.MetadataResponse,
) {
	response.TypeName = request.ProviderTypeName + "_platform_workspace_shared_outputs"
}

func (d *workspaceSharedOutputsDataSource) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	response *datasource.SchemaResponse,
) {
	response.Schema = schema.Schema{
		Description: "Data source for reading the outputs another Harness IaCM workspace shares with this workspace. " +
			"It only works inside a Harness IaCM workspace stage, where Harness supplies a local bundle of the shared outputs " +
			"(" + sharedStateBundlePathEnvironmentVariable + "). It makes no Harness API call and needs no Harness credential. " +
			"Outputs keep their native Terraform types. Sharing requires IaCM plugin 0.312.0 or later and a granted producer " +
			"workspace; without them the bundle is missing and reading fails.",
		Attributes: map[string]schema.Attribute{
			"identifier": schema.StringAttribute{
				Description: "Identifier of the producer workspace whose outputs to read.",
				Required:    true,
			},
			"org_id": schema.StringAttribute{
				Description: "Organization identifier of the organization the producer workspace resides in.",
				Required:    true,
			},
			"project_id": schema.StringAttribute{
				Description: "Project identifier of the project the producer workspace resides in.",
				Required:    true,
			},
			"output_names": schema.SetAttribute{
				Description: "Names of the outputs to read. When set, reading fails with a specific error if the producer has no such " +
					"output or did not share its value. When omitted, every output that carries a value is returned, so a sensitive output " +
					"whose value the producer does not share (the producer prunes sensitive data) is absent from both `outputs` and " +
					"`sensitive_outputs` without a warning. List the names you need here to get a specific error instead.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"outputs": schema.DynamicAttribute{
				Description: "Non-sensitive outputs of the producer workspace as an object keyed by output name, with native types preserved.",
				Computed:    true,
			},
			"sensitive_outputs": schema.DynamicAttribute{
				Description: "Sensitive outputs of the producer workspace as an object keyed by output name, with native types preserved. " +
					"Only present for outputs whose values the producer shares.",
				Computed:  true,
				Sensitive: true,
			},
		},
	}
}

func (d *workspaceSharedOutputsDataSource) Read(
	ctx context.Context,
	request datasource.ReadRequest,
	response *datasource.ReadResponse,
) {
	var data workspaceSharedOutputsModel
	response.Diagnostics.Append(request.Config.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	path := os.Getenv(sharedStateBundlePathEnvironmentVariable)
	if path == "" {
		response.Diagnostics.AddError(missingSharedStateBundleSummary, missingSharedStateBundleDetail)
		return
	}

	outputNames, diags := requestedOutputNames(ctx, data.OutputNames)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	bundle, diags := loadSharedStateBundle(path)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	result, diags := resolveSharedOutputs(
		bundle,
		data.OrgID.ValueString(),
		data.ProjectID.ValueString(),
		data.Identifier.ValueString(),
		outputNames,
	)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	data.Outputs, diags = dynamicFromTerraformValue(ctx, result.Outputs)
	response.Diagnostics.Append(diags...)
	data.SensitiveOutputs, diags = dynamicFromTerraformValue(ctx, result.SensitiveOutputs)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	// Identities and counts only; output values are never logged.
	tflog.Debug(ctx, "Read shared workspace outputs from the stage bundle", map[string]interface{}{
		"producer_org":       data.OrgID.ValueString(),
		"producer_project":   data.ProjectID.ValueString(),
		"producer_workspace": data.Identifier.ValueString(),
	})

	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
}

// requestedOutputNames returns nil when the user did not restrict the outputs.
func requestedOutputNames(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	names := make([]string, 0, len(set.Elements()))
	diags := set.ElementsAs(ctx, &names, false)
	return names, diags
}

func dynamicFromTerraformValue(ctx context.Context, value tftypes.Value) (types.Dynamic, diag.Diagnostics) {
	converted, err := types.DynamicType.ValueFromTerraform(ctx, value)
	if err != nil {
		return types.DynamicNull(), diag.Diagnostics{diag.NewErrorDiagnostic(
			"Unable to convert shared outputs",
			"The shared outputs could not be converted to Terraform values.",
		)}
	}
	dynamicValue, ok := converted.(basetypes.DynamicValue)
	if !ok {
		return types.DynamicNull(), diag.Diagnostics{diag.NewErrorDiagnostic(
			"Unable to convert shared outputs",
			fmt.Sprintf("Unexpected value type %T.", converted),
		)}
	}
	return dynamicValue, nil
}
