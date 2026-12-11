package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

const sharedStateFixtureDirectory = "testdata/shared_state_bundle"

// The bundle fixtures are copies of the frozen contract fixtures
// (iac-server docs/workspace-state-sharing/contracts/fixtures).
var sharedStateFixtureNames = []string{
	"bundle-basic",
	"bundle-sensitive",
	"bundle-sensitive-pruned",
	"bundle-unavailable",
	"bundle-empty",
}

type sharedOutputsRequest struct {
	org         string
	project     string
	identifier  string
	outputNames []string // nil leaves output_names null
}

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(sharedStateFixtureDirectory, name+".json"))
	require.NoError(t, err)
	return path
}

func writeBundle(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shared-state-bundle.json")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o400))
	return path
}

func readSharedOutputs(t *testing.T, request sharedOutputsRequest) (datasource.ReadResponse, workspaceSharedOutputsModel) {
	t.Helper()
	ctx := context.Background()
	dataSource := NewWorkspaceSharedOutputsDataSource()

	var schemaResponse datasource.SchemaResponse
	dataSource.Schema(ctx, datasource.SchemaRequest{}, &schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError())

	terraformType := schemaResponse.Schema.Type().TerraformType(ctx)
	outputNames := tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil)
	if request.outputNames != nil {
		elements := make([]tftypes.Value, 0, len(request.outputNames))
		for _, name := range request.outputNames {
			elements = append(elements, tftypes.NewValue(tftypes.String, name))
		}
		outputNames = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elements)
	}
	config := tfsdk.Config{
		Schema: schemaResponse.Schema,
		Raw: tftypes.NewValue(terraformType, map[string]tftypes.Value{
			"identifier":        tftypes.NewValue(tftypes.String, request.identifier),
			"org_id":            tftypes.NewValue(tftypes.String, request.org),
			"project_id":        tftypes.NewValue(tftypes.String, request.project),
			"output_names":      outputNames,
			"outputs":           tftypes.NewValue(tftypes.DynamicPseudoType, nil),
			"sensitive_outputs": tftypes.NewValue(tftypes.DynamicPseudoType, nil),
		}),
	}
	response := datasource.ReadResponse{
		State: tfsdk.State{
			Schema: schemaResponse.Schema,
			Raw:    tftypes.NewValue(terraformType, nil),
		},
	}
	dataSource.Read(ctx, datasource.ReadRequest{Config: config}, &response)

	var state workspaceSharedOutputsModel
	if !response.Diagnostics.HasError() {
		response.Diagnostics.Append(response.State.Get(ctx, &state)...)
		require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	}
	return response, state
}

func diagnosticText(response datasource.ReadResponse) string {
	var text strings.Builder
	for _, diagnostic := range response.Diagnostics {
		text.WriteString(diagnostic.Summary())
		text.WriteString("\n")
		text.WriteString(diagnostic.Detail())
		text.WriteString("\n")
	}
	return text.String()
}

func objectOf(attributes map[string]attr.Value) types.Dynamic {
	attributeTypes := make(map[string]attr.Type, len(attributes))
	for name, value := range attributes {
		attributeTypes[name] = value.Type(context.Background())
	}
	return types.DynamicValue(types.ObjectValueMust(attributeTypes, attributes))
}

func stringList(values ...string) attr.Value {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}
	return types.ListValueMust(types.StringType, elements)
}

func TestSharedStateFixturesMatchFrozenDigests(t *testing.T) {
	for _, name := range sharedStateFixtureNames {
		t.Run(name, func(t *testing.T) {
			contents, err := os.ReadFile(fixturePath(t, name))
			require.NoError(t, err)
			expected, err := os.ReadFile(strings.TrimSuffix(fixturePath(t, name), ".json") + ".sha256")
			require.NoError(t, err)

			sum := sha256.Sum256(contents)
			require.Equal(t, strings.TrimSpace(string(expected)), hex.EncodeToString(sum[:]))
		})
	}
}

func TestWorkspaceSharedOutputsReadFromFixtures(t *testing.T) {
	emptyObject := objectOf(map[string]attr.Value{})

	tests := []struct {
		name              string
		fixture           string
		request           sharedOutputsRequest
		expectedOutputs   types.Dynamic
		expectedSensitive types.Dynamic
	}{
		{
			name:    "string, list and map outputs keep native types",
			fixture: "bundle-basic",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "core_network"},
			expectedOutputs: objectOf(map[string]attr.Value{
				"vpc_id":     types.StringValue("vpc-0123456789"),
				"subnet_ids": stringList("subnet-aaa", "subnet-bbb"),
				"enabled_features": types.MapValueMust(types.BoolType, map[string]attr.Value{
					"cdn": types.BoolValue(true),
					"waf": types.BoolValue(false),
				}),
			}),
			expectedSensitive: emptyObject,
		},
		{
			name:    "output_names restricts the outputs returned",
			fixture: "bundle-basic",
			request: sharedOutputsRequest{
				org: "platform", project: "network", identifier: "core_network",
				outputNames: []string{"vpc_id", "subnet_ids"},
			},
			expectedOutputs: objectOf(map[string]attr.Value{
				"vpc_id":     types.StringValue("vpc-0123456789"),
				"subnet_ids": stringList("subnet-aaa", "subnet-bbb"),
			}),
			expectedSensitive: emptyObject,
		},
		{
			name:    "an empty output_names returns no outputs",
			fixture: "bundle-basic",
			request: sharedOutputsRequest{
				org: "platform", project: "network", identifier: "core_network",
				outputNames: []string{},
			},
			expectedOutputs:   emptyObject,
			expectedSensitive: emptyObject,
		},
		{
			name:    "a shared sensitive value lands in sensitive_outputs",
			fixture: "bundle-sensitive",
			request: sharedOutputsRequest{org: "platform", project: "data", identifier: "orders_db"},
			expectedOutputs: objectOf(map[string]attr.Value{
				"db_endpoint": types.StringValue("db.internal:5432"),
			}),
			expectedSensitive: objectOf(map[string]attr.Value{
				"db_password": types.StringValue("s3cr3t-value"),
			}),
		},
		{
			name:    "a pruned sensitive output is left out when not requested by name",
			fixture: "bundle-sensitive-pruned",
			request: sharedOutputsRequest{org: "platform", project: "data", identifier: "orders_db"},
			expectedOutputs: objectOf(map[string]attr.Value{
				"db_endpoint": types.StringValue("db.internal:5432"),
			}),
			expectedSensitive: emptyObject,
		},
		{
			name:    "the available producer in a mixed bundle is readable",
			fixture: "bundle-unavailable",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "core_network"},
			expectedOutputs: objectOf(map[string]attr.Value{
				"vpc_id": types.StringValue("vpc-0123456789"),
			}),
			expectedSensitive: emptyObject,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(sharedStateBundlePathEnvironmentVariable, fixturePath(t, test.fixture))

			response, state := readSharedOutputs(t, test.request)

			require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
			require.Equal(t, test.request.identifier, state.Identifier.ValueString())
			require.Equal(t, test.request.org, state.OrgID.ValueString())
			require.Equal(t, test.request.project, state.ProjectID.ValueString())
			require.True(t, test.expectedOutputs.Equal(state.Outputs), "outputs: got %v want %v", state.Outputs, test.expectedOutputs)
			require.True(t, test.expectedSensitive.Equal(state.SensitiveOutputs),
				"sensitive outputs: got %v want %v", state.SensitiveOutputs, test.expectedSensitive)
		})
	}
}

func TestWorkspaceSharedOutputsDiagnostics(t *testing.T) {
	tests := []struct {
		name      string
		fixture   string
		request   sharedOutputsRequest
		wantError []string
		forbidden []string
	}{
		{
			name:    "producer applying",
			fixture: "bundle-unavailable",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "dns"},
			wantError: []string{
				"Shared workspace outputs are unavailable", "platform/network/dns", "PRODUCER_APPLYING",
			},
		},
		{
			name:    "producer has no output projection",
			fixture: "bundle-unavailable",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "new_workspace"},
			wantError: []string{
				"Shared workspace outputs are unavailable", "platform/network/new_workspace", "NO_OUTPUT_PROJECTION",
			},
		},
		{
			name:    "sharing paused",
			fixture: "bundle-unavailable",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "paused_workspace"},
			wantError: []string{
				"Shared workspace outputs are unavailable", "platform/network/paused_workspace", "SHARING_PAUSED",
			},
		},
		{
			name:    "producer not in the bundle",
			fixture: "bundle-empty",
			request: sharedOutputsRequest{org: "platform", project: "network", identifier: "core_network"},
			wantError: []string{
				"Workspace is not shared with this workspace", "platform/network/core_network",
			},
		},
		{
			name:    "producer in another project is not matched by identifier alone",
			fixture: "bundle-basic",
			request: sharedOutputsRequest{org: "platform", project: "other", identifier: "core_network"},
			wantError: []string{
				"Workspace is not shared with this workspace", "platform/other/core_network",
			},
		},
		{
			name:    "missing output lists the available outputs",
			fixture: "bundle-basic",
			request: sharedOutputsRequest{
				org: "platform", project: "network", identifier: "core_network",
				outputNames: []string{"vpc_id", "nope"},
			},
			wantError: []string{
				"Shared output not found", `"nope"`, "enabled_features, subnet_ids, vpc_id",
			},
		},
		{
			name:    "pruned sensitive output read by name",
			fixture: "bundle-sensitive-pruned",
			request: sharedOutputsRequest{
				org: "platform", project: "data", identifier: "orders_db",
				outputNames: []string{"db_password"},
			},
			wantError: []string{
				"Shared output value was not shared", `"db_password"`, "SENSITIVE_PRUNED", "prune-sensitive-data",
			},
		},
		{
			name:    "an available sibling does not hide a pruned output error",
			fixture: "bundle-sensitive-pruned",
			request: sharedOutputsRequest{
				org: "platform", project: "data", identifier: "orders_db",
				outputNames: []string{"db_endpoint", "db_password"},
			},
			wantError: []string{"SENSITIVE_PRUNED"},
			forbidden: []string{"db.internal"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(sharedStateBundlePathEnvironmentVariable, fixturePath(t, test.fixture))

			response, _ := readSharedOutputs(t, test.request)

			require.True(t, response.Diagnostics.HasError())
			text := diagnosticText(response)
			for _, want := range test.wantError {
				require.Contains(t, text, want)
			}
			for _, forbidden := range test.forbidden {
				require.NotContains(t, text, forbidden)
			}
		})
	}
}

func TestWorkspaceSharedOutputsNativeTypes(t *testing.T) {
	const producer = `"org":"o","project":"p","workspace":"w","status":"AVAILABLE","access_level":"OUTPUTS"`
	bundle := `{"schema_version":1,"producers":[{` + producer + `,"outputs":{
		"count":{"type":"number","sensitive":false,"value":3},
		"precise":{"type":"number","sensitive":false,"value":0.1000000000000000055511151231257827},
		"enabled":{"type":"bool","sensitive":false,"value":true},
		"zones":{"type":["set","string"],"sensitive":false,"value":["a","b"]},
		"labels":{"type":["map","string"],"sensitive":false,"value":{"env":"prod"}},
		"settings":{"type":["object",{"name":"string","replicas":"number","tags":["list","string"]}],"sensitive":false,
			"value":{"name":"web","replicas":2,"tags":["x","y"]}},
		"mixed":{"type":["tuple",["string","bool"]],"sensitive":false,"value":["a",true]},
		"nothing":{"type":"dynamic","sensitive":false,"value":null},
		"null_string":{"type":"string","sensitive":false,"value":null},
		"token_map":{"type":["map","string"],"sensitive":true,"value":{"k":"v"}}
	}}]}`
	t.Setenv(sharedStateBundlePathEnvironmentVariable, writeBundle(t, bundle))

	response, state := readSharedOutputs(t, sharedOutputsRequest{org: "o", project: "p", identifier: "w"})

	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	precise, _, err := big.ParseFloat("0.1000000000000000055511151231257827", 10, 512, big.ToNearestEven)
	require.NoError(t, err)
	expected := objectOf(map[string]attr.Value{
		"count":   types.NumberValue(big.NewFloat(3)),
		"precise": types.NumberValue(precise),
		"enabled": types.BoolValue(true),
		"zones": types.SetValueMust(types.StringType, []attr.Value{
			types.StringValue("a"), types.StringValue("b"),
		}),
		"labels": types.MapValueMust(types.StringType, map[string]attr.Value{"env": types.StringValue("prod")}),
		"settings": types.ObjectValueMust(
			map[string]attr.Type{
				"name":     types.StringType,
				"replicas": types.NumberType,
				"tags":     types.ListType{ElemType: types.StringType},
			},
			map[string]attr.Value{
				"name":     types.StringValue("web"),
				"replicas": types.NumberValue(big.NewFloat(2)),
				"tags":     stringList("x", "y"),
			},
		),
		"mixed":       types.TupleValueMust([]attr.Type{types.StringType, types.BoolType}, []attr.Value{types.StringValue("a"), types.BoolValue(true)}),
		"nothing":     types.DynamicNull(),
		"null_string": types.StringNull(),
	})
	require.True(t, expected.Equal(state.Outputs), "got %v want %v", state.Outputs, expected)
	expectedSensitive := objectOf(map[string]attr.Value{
		"token_map": types.MapValueMust(types.StringType, map[string]attr.Value{"k": types.StringValue("v")}),
	})
	require.True(t, expectedSensitive.Equal(state.SensitiveOutputs), "got %v want %v", state.SensitiveOutputs, expectedSensitive)
}

func TestWorkspaceSharedOutputsBundleErrors(t *testing.T) {
	request := sharedOutputsRequest{org: "platform", project: "network", identifier: "core_network"}
	const secret = "never-print-this-secret"

	tests := []struct {
		name      string
		bundle    string
		wantError []string
		forbidden []string
	}{
		{
			name:      "malformed JSON",
			bundle:    `{"schema_version": 1, "producers": [` + secret,
			wantError: []string{"Malformed shared state bundle", "syntax error"},
			forbidden: []string{secret},
		},
		{
			name:      "not an object",
			bundle:    `[1, 2, 3]`,
			wantError: []string{"Malformed shared state bundle"},
		},
		{
			name:      "no schema version",
			bundle:    `{"producers": []}`,
			wantError: []string{"Malformed shared state bundle", "schema_version"},
		},
		{
			name:      "unknown newer schema version",
			bundle:    `{"schema_version": 2, "producers": "future shape"}`,
			wantError: []string{"Unsupported shared state bundle version", "schema_version 2", "supports version 1"},
		},
		{
			name:      "schema version zero",
			bundle:    `{"schema_version": 0, "producers": []}`,
			wantError: []string{"Unsupported shared state bundle version"},
		},
		{
			name:      "schema version of the wrong type",
			bundle:    `{"schema_version": "1", "producers": []}`,
			wantError: []string{"Malformed shared state bundle"},
		},
		{
			name:      "producers of the wrong type",
			bundle:    `{"schema_version": 1, "producers": {"` + secret + `": 1}}`,
			wantError: []string{"Malformed shared state bundle"},
			forbidden: []string{secret},
		},
		{
			name: "output value that does not match its type does not echo the value",
			bundle: `{"schema_version":1,"producers":[{"org":"platform","project":"network","workspace":"core_network",` +
				`"status":"AVAILABLE","outputs":{"vpc_id":{"type":"number","sensitive":true,"value":"` + secret + `"}}}]}`,
			wantError: []string{"Malformed shared output", `"vpc_id"`, "declared type"},
			forbidden: []string{secret},
		},
		{
			name: "output with neither value nor value_omitted",
			bundle: `{"schema_version":1,"producers":[{"org":"platform","project":"network","workspace":"core_network",` +
				`"status":"AVAILABLE","outputs":{"vpc_id":{"type":"string","sensitive":false}}}]}`,
			wantError: []string{"Malformed shared output", "neither a value nor value_omitted"},
		},
		{
			name: "output with an unsupported type",
			bundle: `{"schema_version":1,"producers":[{"org":"platform","project":"network","workspace":"core_network",` +
				`"status":"AVAILABLE","outputs":{"vpc_id":{"type":"function","sensitive":false,"value":"x"}}}]}`,
			wantError: []string{"Malformed shared output", "unsupported type"},
		},
		{
			name: "unrecognized producer status",
			bundle: `{"schema_version":1,"producers":[{"org":"platform","project":"network","workspace":"core_network",` +
				`"status":"SOMETHING_NEW"}]}`,
			wantError: []string{"Malformed shared state bundle", "unrecognized status"},
		},
		{
			name: "unavailable producer with a reason from a newer server",
			bundle: `{"schema_version":1,"producers":[{"org":"platform","project":"network","workspace":"core_network",` +
				`"status":"UNAVAILABLE","unavailable_reason":"SOMETHING_NEW"}]}`,
			wantError: []string{"Shared workspace outputs are unavailable", "SOMETHING_NEW"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(sharedStateBundlePathEnvironmentVariable, writeBundle(t, test.bundle))

			response, _ := readSharedOutputs(t, request)

			require.True(t, response.Diagnostics.HasError())
			text := diagnosticText(response)
			for _, want := range test.wantError {
				require.Contains(t, text, want)
			}
			for _, forbidden := range test.forbidden {
				require.NotContains(t, text, forbidden)
			}
		})
	}
}

func TestWorkspaceSharedOutputsIgnoresUnknownBundleFields(t *testing.T) {
	bundle := `{"schema_version":1,"future_field":{"a":1},"producers":[{"org":"o","project":"p","workspace":"w",` +
		`"status":"AVAILABLE","future":true,"outputs":{"x":{"type":"string","sensitive":false,"value":"v","future":1}}}]}`
	t.Setenv(sharedStateBundlePathEnvironmentVariable, writeBundle(t, bundle))

	response, state := readSharedOutputs(t, sharedOutputsRequest{org: "o", project: "p", identifier: "w"})

	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	require.True(t, objectOf(map[string]attr.Value{"x": types.StringValue("v")}).Equal(state.Outputs))
}

func TestWorkspaceSharedOutputsBundleLocation(t *testing.T) {
	request := sharedOutputsRequest{org: "platform", project: "network", identifier: "core_network"}

	// With no bundle the data source must explain why that happens in practice and point to the docs.
	missingBundleMessages := []string{
		"Shared outputs are only available inside a Harness IaCM workspace stage",
		"The environment variable HARNESS_SHARED_STATE_BUNDLE_PATH is not set",
		"older than 0.312.0",
		"No producer workspace is currently shared with this workspace",
		"outside such a stage",
		"makes no Harness API call",
		"Running outside an IaCM stage",
	}

	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "unset path", env: map[string]string{sharedStateBundlePathEnvironmentVariable: ""}},
		{
			// What an IaCM plugin older than 0.312.0 leaves behind: Harness exported its variables, the plugin
			// ignored them, and the provider variable was never set. The plugin-owned variables are not read.
			name: "plugin-owned variables are not read",
			env: map[string]string{
				sharedStateBundlePathEnvironmentVariable: "",
				"PLUGIN_SHARED_STATE_BUNDLE_PATH":        "/does/not/matter/shared-state-bundle.json",
				"PLUGIN_SHARED_STATE_BUNDLE_SHA256":      "unused",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for name, value := range test.env {
				t.Setenv(name, value)
			}

			response, _ := readSharedOutputs(t, request)

			require.True(t, response.Diagnostics.HasError())
			text := diagnosticText(response)
			for _, want := range missingBundleMessages {
				require.Contains(t, text, want)
			}
		})
	}

	t.Run("unreadable path", func(t *testing.T) {
		t.Setenv(sharedStateBundlePathEnvironmentVariable, filepath.Join(t.TempDir(), "missing.json"))

		response, _ := readSharedOutputs(t, request)

		require.True(t, response.Diagnostics.HasError())
		require.Contains(t, diagnosticText(response), "Unable to read the shared state bundle")
	})

	t.Run("directory instead of a file", func(t *testing.T) {
		t.Setenv(sharedStateBundlePathEnvironmentVariable, t.TempDir())

		response, _ := readSharedOutputs(t, request)

		require.True(t, response.Diagnostics.HasError())
		require.Contains(t, diagnosticText(response), "Unable to read the shared state bundle")
	})
}

func TestWorkspaceSharedOutputsSchema(t *testing.T) {
	var response datasource.SchemaResponse
	NewWorkspaceSharedOutputsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &response)
	require.False(t, response.Diagnostics.HasError())

	attributes := response.Schema.Attributes
	for _, name := range []string{"identifier", "org_id", "project_id"} {
		require.True(t, attributes[name].IsRequired(), name)
		require.False(t, attributes[name].IsSensitive(), name)
	}
	require.True(t, attributes["output_names"].IsOptional())
	require.True(t, attributes["outputs"].IsComputed())
	require.False(t, attributes["outputs"].IsSensitive())
	require.True(t, attributes["sensitive_outputs"].IsComputed())
	require.True(t, attributes["sensitive_outputs"].IsSensitive())
	require.NotContains(t, attributes, "api_key")

	var metadata datasource.MetadataResponse
	NewWorkspaceSharedOutputsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "harness"}, &metadata)
	require.Equal(t, "harness_platform_workspace_shared_outputs", metadata.TypeName)
}
