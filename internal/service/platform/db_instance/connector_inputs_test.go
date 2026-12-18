package dbinstance

import (
	"encoding/json"
	"testing"

	"github.com/harness/harness-go-sdk/harness/dbops"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestBuildDbInstanceConnectorInputs(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceDBInstance().Schema, map[string]interface{}{
		"identifier": "inst1",
		"org_id":     "org",
		"project_id": "proj",
		"name":       "inst1",
		"schema":     "schema1",
		"connector":  "jdbc",
		"connector_inputs": map[string]interface{}{
			"host":   "db1.example.com",
			"dbname": "orders",
		},
	})

	got := buildDbInstance(d).ConnectorInputs
	if len(got) != 2 || got["host"] != "db1.example.com" || got["dbname"] != "orders" {
		t.Fatalf("unexpected connector inputs: %v", got)
	}
}

func TestBuildDbInstanceWithoutConnectorInputsOmitsField(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceDBInstance().Schema, map[string]interface{}{
		"identifier": "inst1",
		"org_id":     "org",
		"project_id": "proj",
		"name":       "inst1",
		"schema":     "schema1",
		"connector":  "jdbc",
	})

	in := buildDbInstance(d)
	if in.ConnectorInputs != nil {
		t.Fatalf("expected nil connector inputs, got %v", in.ConnectorInputs)
	}
	assertConnectorInputsJSON(t, in, false, nil)
}

func TestReadDBInstanceConnectorInputs(t *testing.T) {
	for name, s := range map[string]map[string]*schema.Schema{
		"resource":    ResourceDBInstance().Schema,
		"data source": DataSourceDBInstance().Schema,
	} {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, s, map[string]interface{}{})
			readDBInstanceFor(name, d, &dbops.DbInstanceOut{
				Identifier:      "inst1",
				ConnectorInputs: map[string]string{"host": "db1.example.com"},
			})
			if got := d.Get("connector_inputs.host"); got != "db1.example.com" {
				t.Fatalf("connector_inputs.host = %v", got)
			}
		})
	}
}

func readDBInstanceFor(kind string, d *schema.ResourceData, out *dbops.DbInstanceOut) {
	if kind == "resource" {
		readDBInstance(d, out)
		return
	}
	readDataSourceDBInstance(d, out)
}

func TestBuildDbInstanceUpdateBody(t *testing.T) {
	cases := map[string]struct {
		inputs     map[string]string
		changed    bool
		wantField  bool
		wantInputs map[string]string
	}{
		"unchanged and unset omits the field": {
			inputs: nil, changed: false, wantField: false,
		},
		"removed sends an empty object to clear": {
			inputs: nil, changed: true, wantField: true, wantInputs: map[string]string{},
		},
		"set sends the values": {
			inputs: map[string]string{"host": "db1"}, changed: true, wantField: true, wantInputs: map[string]string{"host": "db1"},
		},
		"unchanged values are still sent": {
			inputs: map[string]string{"host": "db1"}, changed: false, wantField: true, wantInputs: map[string]string{"host": "db1"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := &dbops.DbInstanceIn{Identifier: "inst1", Connector: "jdbc", ConnectorInputs: tc.inputs}
			assertConnectorInputsJSON(t, buildDbInstanceUpdateBody(in, tc.changed), tc.wantField, tc.wantInputs)
		})
	}
}

func assertConnectorInputsJSON(t *testing.T, body interface{}, wantField bool, wantInputs map[string]string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	field, ok := decoded["connectorInputs"]
	if ok != wantField {
		t.Fatalf("connectorInputs present = %v, want %v (body %s)", ok, wantField, raw)
	}
	if !wantField {
		return
	}
	var got map[string]string
	if err := json.Unmarshal(field, &got); err != nil {
		t.Fatalf("connectorInputs is not an object: %s", field)
	}
	if got == nil || len(got) != len(wantInputs) {
		t.Fatalf("connectorInputs = %s, want %v", field, wantInputs)
	}
	for k, v := range wantInputs {
		if got[k] != v {
			t.Fatalf("connectorInputs[%q] = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := decoded["identifier"]; !ok {
		t.Fatalf("embedded fields missing from body %s", raw)
	}
}
