package connector

import (
	"strings"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func jdbcTestConfig(inputs []interface{}) map[string]interface{} {
	cfg := map[string]interface{}{
		"identifier": "jdbc1",
		"name":       "jdbc1",
		"url":        "jdbc:postgresql://<+dbInstanceInputs.host>:5432/<+dbInstanceInputs.dbname>",
		"credentials": []interface{}{
			map[string]interface{}{
				"username":     "admin",
				"password_ref": "account.secret",
			},
		},
	}
	if inputs != nil {
		cfg["inputs"] = inputs
	}
	return cfg
}

func TestBuildConnectorJDBCInputs(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceConnectorJDBC().Schema, jdbcTestConfig([]interface{}{
		map[string]interface{}{"name": "host"},
		map[string]interface{}{"name": "dbname", "default": "postgres"},
	}))

	conn, err := buildConnectorJDBC(d)
	if err != nil {
		t.Fatal(err)
	}
	got := conn.JDBC.Inputs
	want := map[string]nextgen.InputDefinition{
		"host":   {Type_: "string"},
		"dbname": {Type_: "string", Default_: "postgres"},
	}
	if len(got) != len(want) {
		t.Fatalf("inputs = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("inputs[%q] = %+v, want %+v", k, got[k], v)
		}
	}
}

func TestBuildConnectorJDBCWithoutInputs(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceConnectorJDBC().Schema, jdbcTestConfig(nil))
	conn, err := buildConnectorJDBC(d)
	if err != nil {
		t.Fatal(err)
	}
	if got := conn.JDBC.Inputs; got != nil {
		t.Fatalf("expected nil inputs, got %v", got)
	}
}

func TestExpandJDBCInputsRejectsDuplicateNames(t *testing.T) {
	_, err := expandJDBCInputs([]interface{}{
		map[string]interface{}{"name": "host", "default": "a"},
		map[string]interface{}{"name": "host", "default": "b"},
	})
	if err == nil {
		t.Fatal("expected an error for duplicate input names")
	}
}

func TestBuildConnectorJDBCDuplicateInputNames(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceConnectorJDBC().Schema, jdbcTestConfig([]interface{}{
		map[string]interface{}{"name": "host", "default": "a"},
		map[string]interface{}{"name": "host", "default": "b"},
	}))

	conn, err := buildConnectorJDBC(d)
	if err == nil {
		t.Fatal("expected an error for duplicate input names")
	}
	if !strings.Contains(err.Error(), "host") {
		t.Fatalf("error %q should mention the duplicate input name", err)
	}
	if conn != nil {
		t.Fatalf("expected nil connector, got %+v", conn)
	}
}

func TestReadConnectorJDBCInputs(t *testing.T) {
	conn := &nextgen.ConnectorInfo{
		Type_: nextgen.ConnectorTypes.JDBC,
		JDBC: &nextgen.JdbcConnector{
			Url: "jdbc:postgresql://<+dbInstanceInputs.host>:5432/db",
			Auth: &nextgen.JdbcAuthenticationDto{
				Type_:            nextgen.JDBCAuthTypes.UsernamePassword,
				UsernamePassword: &nextgen.JdbcUserNamePasswordDto{Username: "admin", PasswordRef: "account.secret"},
			},
			Inputs: map[string]nextgen.InputDefinition{
				"host": {Default_: "localhost"}, // type omitted by the service means "string"
			},
		},
	}

	for name, s := range map[string]map[string]*schema.Schema{
		"resource":    ResourceConnectorJDBC().Schema,
		"data source": DatasourceConnectorJDBC().Schema,
	} {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, s, map[string]interface{}{})
			if err := readConnectorJDBC(d, conn); err != nil {
				t.Fatal(err)
			}
			inputs := d.Get("inputs").(*schema.Set).List()
			if len(inputs) != 1 {
				t.Fatalf("inputs = %v", inputs)
			}
			input := inputs[0].(map[string]interface{})
			if input["name"] != "host" || input["default"] != "localhost" {
				t.Fatalf("unexpected input %v", input)
			}
		})
	}
}

func TestJDBCInputsSchemaValidation(t *testing.T) {
	fields := ResourceConnectorJDBC().Schema["inputs"].Elem.(*schema.Resource).Schema
	cases := []struct {
		field   string
		value   string
		wantErr bool
	}{
		{"name", "host", false},
		{"name", "_db_name1", false},
		{"name", "1host", true},
		{"name", "db-name", true},
		{"name", "db.name", true},
		{"default", "localhost:5432", false},
		{"default", "a<b+c", false},
		{"default", "<+secrets.getValue(\"x\")>", true},
	}
	for _, tc := range cases {
		_, errs := fields[tc.field].ValidateFunc(tc.value, tc.field)
		if (len(errs) > 0) != tc.wantErr {
			t.Errorf("%s=%q: errors %v, wantErr %v", tc.field, tc.value, errs, tc.wantErr)
		}
	}
}

// The service only supports the string type, so it is not part of the Terraform schema.
func TestJDBCInputsSchemaHasNoType(t *testing.T) {
	for name, s := range map[string]map[string]*schema.Schema{
		"resource":    ResourceConnectorJDBC().Schema,
		"data source": DatasourceConnectorJDBC().Schema,
	} {
		fields := s["inputs"].Elem.(*schema.Resource).Schema
		if _, ok := fields["type"]; ok {
			t.Errorf("%s: inputs must not expose a type attribute", name)
		}
	}
}
