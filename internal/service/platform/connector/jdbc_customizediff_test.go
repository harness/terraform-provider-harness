package connector

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// jdbcPlanInputs runs the resource's real Diff (including CustomizeDiff) against a config that carries a cty
// raw config, as Terraform supplies at plan time. Each input maps attribute names to values; use
// cty.UnknownVal for a value that is not known yet. A nil inputs list means no `inputs` block at all.
func jdbcPlanInputs(t *testing.T, inputs []map[string]cty.Value) error {
	t.Helper()
	return jdbcPlan(t, func(inputsType cty.Type) cty.Value {
		if inputs == nil {
			return cty.NullVal(inputsType)
		}
		elemType := inputsType.ElementType()
		var elems []cty.Value
		for _, in := range inputs {
			fields := map[string]cty.Value{}
			for n, ty := range elemType.AttributeTypes() {
				fields[n] = cty.NullVal(ty)
			}
			for n, v := range in {
				fields[n] = v
			}
			elems = append(elems, cty.ObjectVal(fields))
		}
		return cty.SetVal(elems)
	})
}

func jdbcPlan(t *testing.T, inputsValue func(cty.Type) cty.Value) error {
	t.Helper()
	res := ResourceConnectorJDBC()
	block := res.CoreConfigSchema()
	attrs := map[string]cty.Value{}
	for name, ty := range block.ImpliedType().AttributeTypes() {
		attrs[name] = cty.NullVal(ty)
	}
	attrs["identifier"] = cty.StringVal("jdbc1")
	attrs["name"] = cty.StringVal("jdbc1")
	attrs["url"] = cty.StringVal("jdbc:postgresql://<+dbInstanceInputs.host>:5432/db")
	attrs["inputs"] = inputsValue(block.ImpliedType().AttributeType("inputs"))
	val := cty.ObjectVal(attrs)
	cfg := terraform.NewResourceConfigShimmed(val, block)
	// The gRPC provider hands the raw config to CustomizeDiff through the prior state (see PlanResourceChange).
	state := &terraform.InstanceState{RawConfig: val}
	_, err := res.Diff(context.Background(), state, cfg, nil)
	return err
}

func jdbcInput(name, def string) map[string]cty.Value {
	return map[string]cty.Value{"name": cty.StringVal(name), "default": cty.StringVal(def)}
}

func TestJDBCCustomizeDiffDuplicateInputNames(t *testing.T) {
	err := jdbcPlanInputs(t, []map[string]cty.Value{jdbcInput("host", "a"), jdbcInput("host", "b")})
	if err == nil {
		t.Fatal("expected a plan-time error for duplicate input names")
	}
	if !strings.Contains(err.Error(), "host") {
		t.Fatalf("error %q should mention the duplicate input name", err)
	}
}

// Documents that identical blocks collapse in the cty set before the provider sees them, so no duplicate-name
// error is raised. This exercises the set semantics, not the provider's duplicate check.
func TestJDBCCustomizeDiffIdenticalInputsCollapse(t *testing.T) {
	if err := jdbcPlanInputs(t, []map[string]cty.Value{jdbcInput("host", "a"), jdbcInput("host", "a")}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestJDBCCustomizeDiffDistinctInputNames(t *testing.T) {
	if err := jdbcPlanInputs(t, []map[string]cty.Value{jdbcInput("host", ""), jdbcInput("dbname", "postgres")}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestJDBCCustomizeDiffNoInputs(t *testing.T) {
	if err := jdbcPlanInputs(t, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestJDBCCustomizeDiffUnknownInputNameSkipsCheck(t *testing.T) {
	err := jdbcPlanInputs(t, []map[string]cty.Value{
		{"name": cty.UnknownVal(cty.String), "default": cty.StringVal("a")},
		jdbcInput("host", "b"),
		jdbcInput("host", "c"),
	})
	if err != nil {
		t.Fatalf("check should be skipped while a name is unknown, got: %v", err)
	}
}

// Two unknown names with distinct known defaults must not be reported as duplicates (unknown values may
// resolve to different names at apply time).
func TestJDBCCustomizeDiffMultipleUnknownInputNamesNoError(t *testing.T) {
	err := jdbcPlanInputs(t, []map[string]cty.Value{
		{"name": cty.UnknownVal(cty.String), "default": cty.StringVal("a")},
		{"name": cty.UnknownVal(cty.String), "default": cty.StringVal("b")},
	})
	if err != nil {
		t.Fatalf("check should be skipped while names are unknown, got: %v", err)
	}
}

func TestJDBCCustomizeDiffUnknownInputsSkipsCheck(t *testing.T) {
	err := jdbcPlan(t, func(inputsType cty.Type) cty.Value { return cty.UnknownVal(inputsType) })
	if err != nil {
		t.Fatalf("check should be skipped while inputs is unknown, got: %v", err)
	}
}
