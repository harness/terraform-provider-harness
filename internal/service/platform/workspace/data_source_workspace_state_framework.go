package workspace

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	sharedStateBundlePathEnvironmentVariable   = "PLUGIN_SHARED_STATE_BUNDLE_PATH"
	sharedStateBundleDigestEnvironmentVariable = "PLUGIN_SHARED_STATE_BUNDLE_SHA256"
)

var _ datasource.DataSource = &workspaceStateDataSource{}

type workspaceStateDataSource struct{}

type workspaceStateDataSourceModel struct {
	Workspace types.String  `tfsdk:"workspace"`
	Outputs   types.Dynamic `tfsdk:"outputs"`
}

// NewWorkspaceStateDataSource returns a data source that reads another IaCM
// workspace's outputs from the immutable bundle supplied to the plugin process.
func NewWorkspaceStateDataSource() datasource.DataSource {
	return &workspaceStateDataSource{}
}

func (d *workspaceStateDataSource) Metadata(
	_ context.Context,
	request datasource.MetadataRequest,
	response *datasource.MetadataResponse,
) {
	response.TypeName = request.ProviderTypeName + "_platform_workspace_state"
}

func (d *workspaceStateDataSource) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	response *datasource.SchemaResponse,
) {
	response.Schema = schema.Schema{
		Description: "Reads native Terraform outputs from another IaCM workspace in the same execution. The state bundle is supplied by Harness and this data source does not call the Harness API.",
		Attributes: map[string]schema.Attribute{
			"workspace": schema.StringAttribute{
				Description: "Fully qualified producer workspace reference from the execution's shared state bundle.",
				Required:    true,
			},
			"outputs": schema.DynamicAttribute{
				Description: "Producer workspace outputs with their native Terraform types preserved.",
				Computed:    true,
			},
		},
	}
}

func (d *workspaceStateDataSource) Read(
	ctx context.Context,
	request datasource.ReadRequest,
	response *datasource.ReadResponse,
) {
	var data workspaceStateDataSourceModel
	response.Diagnostics.Append(request.Config.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	path := os.Getenv(sharedStateBundlePathEnvironmentVariable)
	digest := os.Getenv(sharedStateBundleDigestEnvironmentVariable)
	if path == "" || digest == "" {
		response.Diagnostics.AddError(
			"Shared state bundle unavailable",
			"Harness did not provide both PLUGIN_SHARED_STATE_BUNDLE_PATH and PLUGIN_SHARED_STATE_BUNDLE_SHA256.",
		)
		return
	}

	outputs, err := loadWorkspaceStateBundle(path, digest, data.Workspace.ValueString())
	if err != nil {
		response.Diagnostics.AddError("Unable to read workspace state", err.Error())
		return
	}

	data.Outputs = outputs
	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
}
