package contractv1

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/stretchr/testify/require"
)

func TestUnitCustomContractValidation(t *testing.T) {
	factory := func(*testing.T) resource.TestCase { return resource.TestCase{} }
	key := func() string { return "custom" }
	env := func() []string { return nil }
	valid := CustomTest{Name: "Legacy", Configure: func(*testing.T, *resource.TestCase) {}}
	for _, tc := range []struct {
		name    string
		tests   []CustomTest
		invalid bool
	}{
		{"custom only", []CustomTest{valid}, false},
		{"empty suite", nil, true},
		{"missing callback", []CustomTest{{Name: "Missing"}}, true},
		{"blank name", []CustomTest{{Name: " ", Configure: valid.Configure}}, true},
		{"duplicate", []CustomTest{valid, valid}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ResourceAccTestContractV1{TestCase: factory, GetSerializerKey: key, GetRequiredEnv: env, CustomTests: tc.tests}
			d := DataSourceAccTestContractV1{TestCase: factory, GetSerializerKey: key, GetRequiredEnv: env, CustomTests: tc.tests}
			require.Equal(t, tc.invalid, r.validate(false) != nil)
			require.Equal(t, tc.invalid, d.validate(false) != nil)
			// Optional tests cannot replace mandatory declarations in a full contract.
			require.Error(t, r.Validate())
			require.Error(t, d.Validate())
		})
	}
}

func TestUnitCustomContractCoexistence(t *testing.T) {
	factory := func(*testing.T) resource.TestCase { return resource.TestCase{} }
	key := func() string { return "custom" }
	env := func() []string { return nil }
	custom := CustomTest{Name: "Extra", Configure: func(*testing.T, *resource.TestCase) {}}
	r := ResourceAccTestContractV1{TestCase: factory, GetSerializerKey: key, GetRequiredEnv: env}
	d := DataSourceAccTestContractV1{TestCase: factory, GetSerializerKey: key, GetRequiredEnv: env}
	for _, name := range TestOrder {
		r.Definitions = append(r.Definitions, ContractDefinition{TestName: name, UnsupportedReason: "validation fixture"})
	}
	for _, name := range DataSourceTestOrder {
		d.Definitions = append(d.Definitions, DataSourceContractDefinition{TestName: name, UnsupportedReason: "validation fixture"})
	}
	require.NoError(t, r.Validate())
	require.NoError(t, d.Validate())
	r.CustomTests = []CustomTest{custom}
	d.CustomTests = []CustomTest{custom}
	d.DebugSettings.RunOnlyTests = []TestName{custom.Name}
	require.NoError(t, r.Validate())
	require.NoError(t, d.Validate())
	r.CustomTests[0].Name = TestCreateResource
	d.CustomTests[0].Name = TestReadDataSource
	require.ErrorContains(t, r.Validate(), "reserved")
	require.ErrorContains(t, d.Validate(), "reserved")
}
