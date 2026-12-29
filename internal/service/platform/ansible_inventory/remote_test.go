package ansible_inventory

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// remoteInventoryResponse is a show-inventory response in the shape the server
// returns for a remote inventory: the git source plus the inventory vars.
func remoteInventoryResponse(remoteSource string) *nextgen.ShowInventoryResponse {
	return &nextgen.ShowInventoryResponse{
		Identifier: "inv",
		Org:        "org",
		Project:    "proj",
		Name:       "inv",
		Type_:      inventoryTypeRemote,
		Data: json.RawMessage(`{
			"remote_source": ` + remoteSource + `,
			"vars": {"u-1": {"key": "env", "uuid": "u-1", "value": "prod", "value_type": "string"}}
		}`),
	}
}

const mainBranchSource = `{"repository": "inventories", "repository_branch": "main", "repository_path": "prod/hosts.yml"}`

func remoteConfig(remoteSource map[string]interface{}) map[string]interface{} {
	cfg := baseConfig(nil)
	cfg["type"] = inventoryTypeRemote
	cfg["vars"] = []interface{}{map[string]interface{}{"key": "env", "value": "prod", "value_type": "string"}}
	if remoteSource != nil {
		cfg["remote_source"] = []interface{}{remoteSource}
	}
	return cfg
}

func mainBranchConfig() map[string]interface{} {
	return remoteConfig(map[string]interface{}{
		"repository":        "inventories",
		"repository_branch": "main",
		"repository_path":   "prod/hosts.yml",
	})
}

func TestInventorySchemasAreValid(t *testing.T) {
	require.NoError(t, ResourceAnsibleInventory().InternalValidate(nil, true))
	require.NoError(t, DataSourceAnsibleInventory().InternalValidate(nil, false))
}

func TestReadInventory_Remote(t *testing.T) {
	for desc, s := range map[string]map[string]*schema.Schema{
		"resource":    ResourceAnsibleInventory().Schema,
		"data source": DataSourceAnsibleInventory().Schema,
	} {
		t.Run(desc, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, s, map[string]interface{}{})
			require.Nil(t, readInventory(d, remoteInventoryResponse(mainBranchSource)))

			assert.Equal(t, []interface{}{map[string]interface{}{
				"repository":           "inventories",
				"repository_branch":    "main",
				"repository_commit":    "",
				"repository_connector": "",
				"repository_path":      "prod/hosts.yml",
			}}, d.Get("remote_source"))
			assert.Equal(t, 1, d.Get("vars").(*schema.Set).Len())
		})
	}
}

func TestRemoteInventoryDrift_ServerMatchesConfig_PlansNothing(t *testing.T) {
	state := refreshedState(t, remoteInventoryResponse(mainBranchSource))

	diff, err := ResourceAnsibleInventory().SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(mainBranchConfig()), nil)
	require.NoError(t, err)
	assert.True(t, diff.Empty(), "expected no plan, got: %v", diff.Attributes)
}

func TestBuildCreateInventory_Remote(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceAnsibleInventory().Schema, mainBranchConfig())

	body := buildCreateInventory(d)
	assert.Equal(t, inventoryTypeRemote, body.Type_)
	assert.Equal(t, &nextgen.RemoteSource{
		Repository:       "inventories",
		RepositoryBranch: "main",
		RepositoryPath:   "prod/hosts.yml",
	}, body.RemoteSource)
	assert.Nil(t, body.PluginOptions)
	assert.Empty(t, body.Groups)
}

func TestReconcileRemoteInventory(t *testing.T) {
	const remotePath = "/iacm/api/orgs/org/projects/proj/ansible/inventory/inv/remote"

	testCases := map[string]struct {
		config    map[string]interface{}
		wantPaths []string
		wantBody  string
	}{
		"Given the branch is swapped for a commit - then the git source is replaced in place": {
			config: remoteConfig(map[string]interface{}{
				"repository":           "inventories",
				"repository_commit":    "abc10ed",
				"repository_connector": "account.github",
				"repository_path":      "prod/hosts.yml",
			}),
			wantPaths: []string{remotePath},
			wantBody:  `{"repository":"inventories","repository_commit":"abc10ed","repository_connector":"account.github","repository_path":"prod/hosts.yml"}`,
		},
		"Given only vars change - then the git source is left alone": {
			config: func() map[string]interface{} {
				cfg := mainBranchConfig()
				cfg["vars"] = []interface{}{map[string]interface{}{"key": "env", "value": "staging", "value_type": "string"}}
				return cfg
			}(),
			wantPaths: []string{"/iacm/api/orgs/org/projects/proj/ansible/inventory/inv/vars"},
		},
	}

	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			state := refreshedState(t, remoteInventoryResponse(mainBranchSource))
			_, d := planAndCaptureUpdate(t, state, tc.config)

			client, calls := recordingClient(t)
			require.Nil(t, reconcileRemoteInventory(context.Background(), client, d, testScope))

			got := calls()
			var paths []string
			for _, c := range got {
				assert.Equal(t, http.MethodPut, c.method)
				paths = append(paths, c.path)
			}
			assert.Equal(t, tc.wantPaths, paths)
			if tc.wantBody != "" {
				assert.JSONEq(t, tc.wantBody, string(got[0].body["remote_source"]))
			}
		})
	}
}

func TestRemoteSourceValidation(t *testing.T) {
	git := map[string]interface{}{"repository": "inventories", "repository_path": "hosts.yml"}

	testCases := map[string]struct {
		config  func() map[string]interface{}
		wantErr string
	}{
		"Given type remote without remote_source - then the plan fails": {
			config:  func() map[string]interface{} { return remoteConfig(nil) },
			wantErr: `remote_source is required when type is "remote"`,
		},
		"Given remote_source on a manual inventory - then the plan fails": {
			config: func() map[string]interface{} {
				cfg := baseConfig(nil)
				cfg["remote_source"] = []interface{}{git}
				return cfg
			},
			wantErr: `remote_source is only valid when type is "remote"`,
		},
		"Given remote_source alongside groups - then the config is rejected": {
			config: func() map[string]interface{} {
				cfg := remoteConfig(git)
				cfg["groups"] = []interface{}{map[string]interface{}{"identifier": "web", "name": "web"}}
				return cfg
			},
			wantErr: `"remote_source": conflicts with groups`,
		},
		"Given both a branch and a commit - then the config is rejected": {
			config: func() map[string]interface{} {
				return remoteConfig(map[string]interface{}{
					"repository":        "inventories",
					"repository_branch": "main",
					"repository_commit": "abc10ed",
					"repository_path":   "hosts.yml",
				})
			},
			// Either side of the conflict can be reported first.
			wantErr: "Conflicting configuration arguments",
		},
		"Given a complete remote config - then it is accepted": {
			config: func() map[string]interface{} { return remoteConfig(git) },
		},
	}

	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			r := ResourceAnsibleInventory()
			cfg := terraform.NewResourceConfigRaw(tc.config())

			var errs []string
			for _, d := range r.Validate(cfg) {
				errs = append(errs, d.Summary+": "+d.Detail)
			}
			if _, err := r.SimpleDiff(context.Background(), &terraform.InstanceState{}, cfg, nil); err != nil {
				errs = append(errs, err.Error())
			}

			if tc.wantErr == "" {
				assert.Empty(t, errs)
				return
			}
			require.NotEmpty(t, errs)
			assert.Contains(t, errs[0], tc.wantErr)
		})
	}
}
