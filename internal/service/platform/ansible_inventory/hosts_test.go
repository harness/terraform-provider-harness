package ansible_inventory

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// IAC-11228: host-level vars on manual inventories.

var portVar = nextgen.AnsibleVariable{Key: "ansible_port", Value: "2222", ValueType: "string"}

func groupItem(id string, hosts ...string) interface{} {
	hs := make([]interface{}, 0, len(hosts))
	for _, h := range hosts {
		hs = append(hs, h)
	}
	return map[string]interface{}{"identifier": id, "name": id, "hosts": hs, "vars": nil}
}

func hostItem(addr string, vars ...nextgen.AnsibleVariable) interface{} {
	set := schema.NewSet(schema.HashResource(ansibleVariableSchema(false)), nil)
	for _, v := range vars {
		set.Add(map[string]interface{}{"key": v.Key, "value": v.Value, "value_type": v.ValueType, "file_name": v.FileName})
	}
	return map[string]interface{}{"address": addr, "vars": set}
}

func TestHostSpecs(t *testing.T) {
	specs, err := hostSpecs(
		[]interface{}{groupItem("web", "web1", "web2"), groupItem("db", "web1")},
		[]interface{}{hostItem("web1", portVar), hostItem("bastion")},
	)
	require.NoError(t, err)

	sort.Strings(specs["web1"].groups)
	assert.Equal(t, hostSpec{groups: []string{"db", "web"}, vars: []nextgen.AnsibleVariable{portVar}}, specs["web1"])
	assert.Equal(t, hostSpec{groups: []string{"web"}}, specs["web2"])
	assert.Equal(t, hostSpec{}, specs["bastion"], "a host only in the hosts block belongs to no group")
	assert.Len(t, specs, 3)
}

func TestHostSpecs_DuplicateAddressIsRejected(t *testing.T) {
	_, err := hostSpecs(nil, []interface{}{hostItem("web1", portVar), hostItem("web1")})
	assert.ErrorContains(t, err, `host "web1" is declared more than once`)
}

func TestFlattenHosts(t *testing.T) {
	webVars := nextgen.AnsibleHost{"u-1": portVar}
	inv := nextgen.ManualInventory{
		Groups: map[string]nextgen.AnsibleGroup{
			"web": {Hosts: map[string]nextgen.AnsibleHost{"web1": webVars, "web2": nil}},
			"db":  {Hosts: map[string]nextgen.AnsibleHost{"web1": webVars}},
		},
		Hosts: map[string]nextgen.AnsibleHost{"web1": webVars, "web2": nil, "bastion": nil},
	}

	got := map[string][]interface{}{}
	for _, item := range flattenHosts(inv) {
		m := item.(map[string]interface{})
		got[m["address"].(string)] = m["vars"].([]interface{})
	}

	assert.Len(t, got, 2, "web2 is grouped with no vars, so groups.hosts already describes it")
	assert.Len(t, got["web1"], 1, "a host in two groups is listed once")
	assert.Contains(t, got, "bastion", "a host in no group is listed even without vars")
}

type recordedCall struct {
	method string
	path   string
	body   map[string]json.RawMessage
}

func recordingClient(t *testing.T) (*nextgen.APIClient, func() []recordedCall) {
	t.Helper()
	var (
		mu    sync.Mutex
		calls []recordedCall
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		call := recordedCall{method: r.Method, path: r.URL.Path}
		if len(raw) > 0 {
			require.NoError(t, json.Unmarshal(raw, &call.body))
		}
		mu.Lock()
		calls = append(calls, call)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	httpClient := retryablehttp.NewClient()
	httpClient.RetryMax = 0
	httpClient.Logger = nil
	client := nextgen.NewAPIClient(&nextgen.Configuration{
		BasePath:      server.URL,
		DefaultHeader: map[string]string{},
		HTTPClient:    httpClient,
	})
	return client, func() []recordedCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]recordedCall(nil), calls...)
	}
}

var testScope = inventoryScope{account: "acc", org: "org", project: "proj", invID: "inv"}

func TestReconcileHosts(t *testing.T) {
	const hostsPath = "/iacm/api/orgs/org/projects/proj/ansible/inventory/inv/hosts"

	testCases := map[string]struct {
		old, desired map[string]hostSpec
		wantMethod   string
		wantPath     string
		wantGroups   string
		wantVars     string
	}{
		"Given a host var added - then vars are sent and membership is kept": {
			old:        map[string]hostSpec{"web1": {groups: []string{"web"}}},
			desired:    map[string]hostSpec{"web1": {groups: []string{"web"}, vars: []nextgen.AnsibleVariable{portVar}}},
			wantMethod: http.MethodPost,
			wantPath:   hostsPath,
			wantGroups: `null`,
			wantVars:   `[{"key":"ansible_port","value":"2222","value_type":"string"}]`,
		},
		"Given the last host var removed - then an empty vars list clears it": {
			old:        map[string]hostSpec{"web1": {groups: []string{"web"}, vars: []nextgen.AnsibleVariable{portVar}}},
			desired:    map[string]hostSpec{"web1": {groups: []string{"web"}}},
			wantMethod: http.MethodPost,
			wantPath:   hostsPath,
			wantGroups: `null`,
			wantVars:   `[]`,
		},
		"Given a host moved between groups - then groups are sent and vars are kept": {
			old:        map[string]hostSpec{"web1": {groups: []string{"web", "db"}, vars: []nextgen.AnsibleVariable{portVar}}},
			desired:    map[string]hostSpec{"web1": {groups: []string{"db"}, vars: []nextgen.AnsibleVariable{portVar}}},
			wantMethod: http.MethodPost,
			wantPath:   hostsPath,
			wantGroups: `["db"]`,
			wantVars:   `null`,
		},
		"Given a host removed from its last group but kept in hosts - then it becomes ungrouped": {
			old:        map[string]hostSpec{"web1": {groups: []string{"web"}}},
			desired:    map[string]hostSpec{"web1": {}},
			wantMethod: http.MethodPost,
			wantPath:   hostsPath,
			wantGroups: `[]`,
			wantVars:   `null`,
		},
		"Given a new host in no group - then it is created with its vars": {
			old:        map[string]hostSpec{},
			desired:    map[string]hostSpec{"bastion": {vars: []nextgen.AnsibleVariable{portVar}}},
			wantMethod: http.MethodPost,
			wantPath:   hostsPath,
			wantGroups: `[]`,
			wantVars:   `[{"key":"ansible_port","value":"2222","value_type":"string"}]`,
		},
		"Given a host no longer declared anywhere - then it is deleted": {
			old:        map[string]hostSpec{"web1": {groups: []string{"web"}}},
			desired:    map[string]hostSpec{},
			wantMethod: http.MethodDelete,
			wantPath:   hostsPath + "/web1",
		},
	}

	for desc, tc := range testCases {
		tc := tc
		t.Run(desc, func(t *testing.T) {
			client, calls := recordingClient(t)
			require.Nil(t, reconcileHosts(context.Background(), client, testScope, tc.old, tc.desired))

			got := calls()
			require.Len(t, got, 1)
			assert.Equal(t, tc.wantMethod, got[0].method)
			assert.Equal(t, tc.wantPath, got[0].path)
			if tc.wantMethod == http.MethodPost {
				assert.JSONEq(t, tc.wantGroups, string(got[0].body["groups"]))
				assert.JSONEq(t, tc.wantVars, string(got[0].body["vars"]))
			}
		})
	}
}

// manualInventoryResponse is a show-inventory response in the shape the server
// returns: top-level hosts lists every host, grouped or not, with its vars.
func manualInventoryResponse(webHostVars string) *nextgen.ShowInventoryResponse {
	return &nextgen.ShowInventoryResponse{
		Identifier: "inv",
		Org:        "org",
		Project:    "proj",
		Name:       "inv",
		Type_:      inventoryTypeManual,
		Data: json.RawMessage(`{
			"groups": {"web": {"name": "web", "hosts": {"web1": ` + webHostVars + `}}},
			"hosts": {"web1": ` + webHostVars + `}
		}`),
	}
}

const webHostPortVar = `{"u-1": {"key": "ansible_port", "uuid": "u-1", "value": "2222", "value_type": "string"}}`

func hostsConfig(hosts ...interface{}) map[string]interface{} {
	cfg := baseConfig(nil)
	cfg["groups"] = []interface{}{
		map[string]interface{}{"identifier": "web", "name": "web", "hosts": []interface{}{"web1"}},
	}
	if hosts != nil {
		cfg["hosts"] = hosts
	}
	return cfg
}

func TestHostVarDrift_NoHostVarsAnywhere_PlansNothing(t *testing.T) {
	state := refreshedState(t, manualInventoryResponse(`null`))

	diff, err := ResourceAnsibleInventory().SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(hostsConfig()), nil)
	require.NoError(t, err)
	assert.True(t, diff.Empty(), "configs that never use hosts must not see a diff, got: %v", diff.Attributes)
}

func TestHostVarDrift_ServerMatchesConfig_PlansNothing(t *testing.T) {
	state := refreshedState(t, manualInventoryResponse(webHostPortVar))
	cfg := hostsConfig(map[string]interface{}{
		"address": "web1",
		"vars":    []interface{}{map[string]interface{}{"key": "ansible_port", "value": "2222", "value_type": "string"}},
	})

	diff, err := ResourceAnsibleInventory().SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
	require.NoError(t, err)
	assert.True(t, diff.Empty(), "expected no plan, got: %v", diff.Attributes)
}

// A host var added in the UI, with no hosts block in config, must be planned
// for removal and cleared with an empty vars list.
func TestHostVarDrift_AddedOutsideTerraform_IsRemoved(t *testing.T) {
	state := refreshedState(t, manualInventoryResponse(webHostPortVar))

	diff, d := planAndCaptureUpdate(t, state, hostsConfig())
	assert.False(t, diff.Empty())
	require.True(t, d.HasChange("hosts"))

	oldG, newG := changedGroupSets(d, "groups")
	oldH, newH := changedGroupSets(d, "hosts")
	oldHosts, err := hostSpecs(oldG, oldH)
	require.NoError(t, err)
	newHosts, err := hostSpecs(newG, newH)
	require.NoError(t, err)

	client, calls := recordingClient(t)
	require.Nil(t, reconcileHosts(context.Background(), client, testScope, oldHosts, newHosts))

	got := calls()
	require.Len(t, got, 1)
	assert.JSONEq(t, `[]`, string(got[0].body["vars"]))
	assert.JSONEq(t, `null`, string(got[0].body["groups"]))
}

// create-host upserts every group it names and resets that group's name to its
// identifier, so the host phase has to run before the phases that set group
// names. These tests run the whole manual reconcile and check that the last call
// touching a group is the one that carries its configured name.

// callIndexes returns the positions of calls whose method matches and whose path
// contains pathPart.
func callIndexes(calls []recordedCall, method, pathPart string) []int {
	var out []int
	for i, c := range calls {
		if c.method == method && strings.Contains(c.path, pathPart) {
			out = append(out, i)
		}
	}
	return out
}

func groupConfig(name string, hosts ...interface{}) map[string]interface{} {
	cfg := baseConfig(nil)
	cfg["groups"] = []interface{}{
		map[string]interface{}{"identifier": "web", "name": name, "hosts": hosts},
	}
	return cfg
}

func TestReconcileManualInventory_NewGroupWithCustomNameKeepsItsName(t *testing.T) {
	state := refreshedState(t, &nextgen.ShowInventoryResponse{
		Identifier: "inv", Org: "org", Project: "proj", Name: "inv", Type_: inventoryTypeManual,
		Data: json.RawMessage(`{"groups": {}}`),
	})
	_, d := planAndCaptureUpdate(t, state, groupConfig("Web Servers", "web1"))

	client, calls := recordingClient(t)
	require.Nil(t, reconcileManualInventory(context.Background(), client, d, testScope))

	got := calls()
	hostCalls := callIndexes(got, http.MethodPost, "/hosts")
	groupCalls := callIndexes(got, http.MethodPost, "/groups")
	require.Len(t, hostCalls, 1)
	require.Len(t, groupCalls, 1)
	assert.Less(t, hostCalls[0], groupCalls[0], "the host phase must run before the group is created with its name")
	assert.JSONEq(t, `"Web Servers"`, string(got[groupCalls[0]].body["name"]))
}

func TestReconcileManualInventory_RenamedGroupWithHostChangeKeepsItsName(t *testing.T) {
	state := refreshedState(t, manualInventoryResponse(`null`)) // group web holds web1
	_, d := planAndCaptureUpdate(t, state, groupConfig("Web Servers", "web1", "web2"))

	client, calls := recordingClient(t)
	require.Nil(t, reconcileManualInventory(context.Background(), client, d, testScope))

	got := calls()
	hostCalls := callIndexes(got, http.MethodPost, "/hosts")
	groupCalls := callIndexes(got, http.MethodPut, "/groups/web")
	require.Len(t, hostCalls, 1, "web2 joins the group")
	require.Len(t, groupCalls, 1)
	assert.Less(t, hostCalls[0], groupCalls[0], "the group rename must land after create-host resets the name")
	assert.JSONEq(t, `"Web Servers"`, string(got[groupCalls[0]].body["name"]))
}

func TestReconcileHosts_UnchangedHostsMakeNoCalls(t *testing.T) {
	client, calls := recordingClient(t)
	specs := map[string]hostSpec{
		"web1": {groups: []string{"web", "db"}, vars: []nextgen.AnsibleVariable{portVar}},
	}
	reordered := map[string]hostSpec{
		"web1": {groups: []string{"db", "web"}, vars: []nextgen.AnsibleVariable{portVar}},
	}

	require.Nil(t, reconcileHosts(context.Background(), client, testScope, specs, reordered))
	assert.Empty(t, calls())
}
