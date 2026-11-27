package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

const workspaceStateBundleFixture = `{"schema_version":1,"producers":{"default/project/network":{"available":true,"outputs":{"vpc_id":{"value":"vpc-123","type":"string"},"replicas":{"value":3,"type":"number"},"enabled":{"value":true,"type":"bool"},"zones":{"value":["a","b"],"type":["list","string"]},"labels":{"value":{"env":"prod"},"type":["map","string"]},"metadata":{"value":{"name":"network","public":false},"type":["object",{"name":"string","public":"bool"}]}}}}}`

const workspaceStateBundleDigest = "753ea168e6d9e3f530ce632324792fee443d9e8a63f0073efa4e5a0c96af0f35"

func readWorkspaceState(t *testing.T, workspace string) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	dataSource := NewWorkspaceStateDataSource()

	var schemaResponse datasource.SchemaResponse
	dataSource.Schema(ctx, datasource.SchemaRequest{}, &schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError())

	terraformType := schemaResponse.Schema.Type().TerraformType(ctx)
	config := tfsdk.Config{
		Schema: schemaResponse.Schema,
		Raw: tftypes.NewValue(terraformType, map[string]tftypes.Value{
			"workspace": tftypes.NewValue(tftypes.String, workspace),
			"outputs":   tftypes.NewValue(tftypes.DynamicPseudoType, nil),
		}),
	}
	response := datasource.ReadResponse{
		State: tfsdk.State{
			Schema: schemaResponse.Schema,
			Raw:    tftypes.NewValue(terraformType, nil),
		},
	}
	dataSource.Read(ctx, datasource.ReadRequest{Config: config}, &response)
	return response
}

func TestWorkspaceStateDataSourceReadsBundleWithoutProviderSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(path, []byte(workspaceStateBundleFixture), 0o400))
	t.Setenv(sharedStateBundlePathEnvironmentVariable, path)
	t.Setenv(sharedStateBundleDigestEnvironmentVariable, workspaceStateBundleDigest)

	response := readWorkspaceState(t, "default/project/network")

	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	var state workspaceStateDataSourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &state)...)
	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
	require.Equal(t, "default/project/network", state.Workspace.ValueString())
	require.Equal(t, "vpc-123", state.Outputs.UnderlyingValue().(types.Object).Attributes()["vpc_id"].(types.String).ValueString())
}

func TestWorkspaceStateDataSourceRequiresBundleEnvironment(t *testing.T) {
	t.Setenv(sharedStateBundlePathEnvironmentVariable, "")
	t.Setenv(sharedStateBundleDigestEnvironmentVariable, "")

	response := readWorkspaceState(t, "default/project/network")

	require.True(t, response.Diagnostics.HasError())
	require.Equal(t, "Shared state bundle unavailable", response.Diagnostics[0].Summary())
}

func TestWorkspaceStateDataSourceSchema(t *testing.T) {
	var response datasource.SchemaResponse
	NewWorkspaceStateDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &response)

	require.False(t, response.Diagnostics.HasError())
	require.True(t, response.Schema.Attributes["workspace"].IsRequired())
	require.True(t, response.Schema.Attributes["outputs"].IsComputed())
}

func TestWorkspaceStateDataSourceSerializesDynamicCollection(t *testing.T) {
	bundle := `{"schema_version":1,"producers":{"default/project/network":{"available":true,"outputs":{"mixed":{"value":["network",{"enabled":true},null],"type":["list","dynamic"]}}}}}`
	path := filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(path, []byte(bundle), 0o400))
	t.Setenv(sharedStateBundlePathEnvironmentVariable, path)
	t.Setenv(sharedStateBundleDigestEnvironmentVariable, fmt.Sprintf("%x", sha256.Sum256([]byte(bundle))))

	response := readWorkspaceState(t, "default/project/network")

	require.False(t, response.Diagnostics.HasError(), "%v", response.Diagnostics)
}

func TestLoadWorkspaceStateBundlePreservesNativeOutputTypes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(path, []byte(workspaceStateBundleFixture), 0o400))

	got, err := loadWorkspaceStateBundle(path, workspaceStateBundleDigest, "default/project/network")

	require.NoError(t, err)
	require.Equal(t, types.DynamicValue(types.ObjectValueMust(
		map[string]attr.Type{
			"enabled":  types.BoolType,
			"labels":   types.MapType{ElemType: types.StringType},
			"metadata": types.ObjectType{AttrTypes: map[string]attr.Type{"name": types.StringType, "public": types.BoolType}},
			"replicas": types.NumberType,
			"vpc_id":   types.StringType,
			"zones":    types.ListType{ElemType: types.StringType},
		},
		map[string]attr.Value{
			"enabled": types.BoolValue(true),
			"labels": types.MapValueMust(types.StringType, map[string]attr.Value{
				"env": types.StringValue("prod"),
			}),
			"metadata": types.ObjectValueMust(
				map[string]attr.Type{"name": types.StringType, "public": types.BoolType},
				map[string]attr.Value{"name": types.StringValue("network"), "public": types.BoolValue(false)},
			),
			"replicas": types.NumberValue(big.NewFloat(3).SetPrec(512)),
			"vpc_id":   types.StringValue("vpc-123"),
			"zones": types.ListValueMust(types.StringType, []attr.Value{
				types.StringValue("a"),
				types.StringValue("b"),
			}),
		},
	)), got)
}

func TestLoadWorkspaceStateBundleRejectsInvalidContracts(t *testing.T) {
	writeBundle := func(t *testing.T, contents string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "bundle.json")
		require.NoError(t, os.WriteFile(path, []byte(contents), 0o400))
		return path
	}

	tests := map[string]struct {
		contents  string
		digest    string
		workspace string
		want      string
	}{
		"digest mismatch": {
			contents:  workspaceStateBundleFixture,
			digest:    "0000000000000000000000000000000000000000000000000000000000000000",
			workspace: "default/project/network",
			want:      "digest mismatch",
		},
		"unsupported schema": {
			contents:  `{"schema_version":2,"producers":{}}`,
			digest:    "71da36f0727c4552230d333a08526cdcaa398a9a41afef546121fce8e6372e0f",
			workspace: "default/project/network",
			want:      "unsupported shared state bundle schema version 2",
		},
		"missing producer": {
			contents:  workspaceStateBundleFixture,
			digest:    workspaceStateBundleDigest,
			workspace: "default/project/missing",
			want:      `producer "default/project/missing" is not present`,
		},
		"unavailable producer": {
			contents:  `{"schema_version":1,"producers":{"default/project/network":{"available":false,"unavailable_reason":"producer is applying","outputs":{}}}}`,
			digest:    "7e33c2857280a17cd728bb0e6eb9ccd9a969f32b24dadbb5ce2209900ea3894a",
			workspace: "default/project/network",
			want:      "producer is applying",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadWorkspaceStateBundle(writeBundle(t, tt.contents), tt.digest, tt.workspace)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestTerraformOutputValueSupportsDynamicCollections(t *testing.T) {
	got, err := terraformOutputValue(
		json.RawMessage(`{"name":"network","zones":["a",null],"enabled":true}`),
		json.RawMessage(`"dynamic"`),
	)

	require.NoError(t, err)
	require.Equal(t, types.DynamicValue(types.ObjectValueMust(
		map[string]attr.Type{
			"name":    types.StringType,
			"zones":   types.TupleType{ElemTypes: []attr.Type{types.StringType, types.DynamicType}},
			"enabled": types.BoolType,
		},
		map[string]attr.Value{
			"name": types.StringValue("network"),
			"zones": types.TupleValueMust(
				[]attr.Type{types.StringType, types.DynamicType},
				[]attr.Value{types.StringValue("a"), types.DynamicNull()},
			),
			"enabled": types.BoolValue(true),
		},
	)), got)
}

func TestTerraformOutputValueSupportsNestedDynamicValues(t *testing.T) {
	got, err := terraformOutputValue(
		json.RawMessage(`["network",{"enabled":true},null]`),
		json.RawMessage(`["list","dynamic"]`),
	)

	require.NoError(t, err)
	require.Equal(t, types.TupleValueMust(
		[]attr.Type{
			types.StringType,
			types.ObjectType{AttrTypes: map[string]attr.Type{"enabled": types.BoolType}},
			types.DynamicType,
		},
		[]attr.Value{
			types.StringValue("network"),
			types.ObjectValueMust(
				map[string]attr.Type{"enabled": types.BoolType},
				map[string]attr.Value{"enabled": types.BoolValue(true)},
			),
			types.DynamicNull(),
		},
	), got)
}

func TestTerraformOutputValuePreservesTerraformNumberPrecision(t *testing.T) {
	const number = "1234567890123456789012345678901234567890.123456789012345678901234567890123456789"

	got, err := terraformOutputValue(json.RawMessage(number), json.RawMessage(`"number"`))

	require.NoError(t, err)
	numberValue := got.(types.Number).ValueBigFloat()
	require.Equal(t, uint(512), numberValue.Prec())
	require.Equal(t, number, numberValue.Text('f', 39))
}

func TestTerraformOutputValueRejectsObjectShapeMismatch(t *testing.T) {
	for name, value := range map[string]string{
		"missing attribute": `{"name":"network"}`,
		"extra attribute":   `{"name":"network","public":false,"extra":"value"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := terraformOutputValue(
				json.RawMessage(value),
				json.RawMessage(`["object",{"name":"string","public":"bool"}]`),
			)

			require.ErrorContains(t, err, "object value keys do not match")
		})
	}
}
