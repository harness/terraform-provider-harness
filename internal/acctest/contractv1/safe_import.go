package contractv1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SafeImportContract exercises SDK planning, state and the real Harness client
// against a local API. Scope maps HCL keys to Harness query parameter names.
type SafeImportContract struct {
	Resource, DataSource *schema.Resource
	Entity               string
	Scope                map[string]string
	// Preserved fields are supplied by Harness and must survive reconciliation.
	Preserved map[string]interface{}
	ImportID  string
}

type localTransport struct{ handler http.Handler }

func (l localTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	l.handler.ServeHTTP(w, req)
	return w.Result(), nil
}

func (c SafeImportContract) RunResource(t *testing.T)   { t.Helper(); c.run(t, false) }
func (c SafeImportContract) RunDataSource(t *testing.T) { t.Helper(); c.run(t, true) }

func (c SafeImportContract) run(t *testing.T, dataSource bool) {
	t.Helper()
	const auto = internal.ImportStrategyAutoImportIfExists
	const diff = internal.ImportStrategyDiffIfExists
	for _, tc := range []struct {
		name, strategy, methods string
		status                  int
		wantError               string
	}{
		{"default", "", "POST", 200, ""},
		{"missing", auto, "GET POST", 404, ""},
		{"missingDiff", diff, "GET GET POST", 404, ""},
		{"autoImportExternallyCreated", auto, "GET PUT", 200, ""},
		{"equal", auto, "GET", 200, ""},
		{"diff", diff, "GET", 200, `name: "before" -> "after"`},
		{"equalDiff", diff, "GET", 200, "no configuration differences"},
		{"applyDiff", diff, "GET", 200, "remote -> HCL"},
		{"forbidden", auto, "GET", 403, "discover"},
		{"serverError", diff, "GET", 500, "discover"},
		{"empty", auto, "GET", 200, "empty Harness response"},
		{"wrongIdentity", auto, "GET", 200, "unexpected remote"},
		{"wrongUpdateIdentity", auto, "GET PUT", 200, "unexpected remote identifier"},
		{"configuredComputed", auto, "GET PUT", 200, ""},
		{"emptyCreateResponse", "", "POST", 200, "empty"},
		{"emptyUpdateResponse", auto, "GET PUT", 200, "empty"},
		{"failedUpdate", auto, "GET PUT", 200, "failed"},
		{"manualImport", auto, "GET", 200, ""},
		{"tags", diff, "GET", 200, `tags: ["a:old" "z"] -> ["a:new" "b"]`},
		{"tracked", diff, "PUT", 200, ""},
		{"delete", auto, "DELETE", 200, ""},
		{"failedDelete", auto, "DELETE", 403, ""},
		{"invalidIdentity", auto, "", 200, "complete identity"},
		{"invalidStrategy", "unexpected", "", 200, "invalid import_strategy"},
		{"dataByID", auto, "GET", 200, ""},
		{"dataMissing", diff, "GET", 404, "not found"},
		{"dataInvalid", auto, "", 200, "either identifier or name"},
		{"dataByName", diff, "GET", 200, ""},
	} {
		if strings.HasPrefix(tc.name, "data") != dataSource {
			continue
		}
		// Override optional computed fields while leaving read-only fields intact.
		overrides := map[string]string{}
		if tc.name == "configuredComputed" {
			for k := range c.Preserved {
				if f := c.Resource.Schema[k]; f != nil && f.Computed && f.Optional && f.Type == schema.TypeString {
					overrides[k] = "configured"
				}
			}
			if len(overrides) == 0 {
				continue
			}
		}
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]interface{}{"identifier": "example", "name": "after"}
			remote := map[string]interface{}{"identifier": "example", "name": "before"}
			for key, param := range c.Scope {
				cfg[key] = "scope"
				remote[param] = "scope"
			}
			for k, v := range c.Preserved {
				remote[k] = v
			}
			if tc.name == "configuredComputed" {
				remote["name"] = "after"
				for k, v := range overrides {
					cfg[k] = v
				}
			}
			if tc.name == "tags" {
				remote["tags"] = map[string]string{"z": "", "a": "old"}
				cfg["tags"] = []interface{}{"b", "a:new"}
			}
			if strings.HasPrefix(tc.name, "equal") {
				remote["name"] = "after"
			}
			if tc.name == "invalidIdentity" {
				cfg["identifier"] = "invalid/id"
			}
			if tc.name == "wrongIdentity" {
				remote["identifier"] = "other"
				for _, param := range c.Scope {
					remote["identifier"] = "example"
					remote[param] = "other"
				}
			}
			var calls []string
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Method)
				q := r.URL.Query()
				assert.Equal(t, "account", q.Get("accountIdentifier"))
				for _, param := range c.Scope {
					assert.Equal(t, "scope", q.Get(param))
				}
				path := "/ng/api/" + c.Entity + "s"
				if r.Method != "POST" && tc.name != "dataByName" {
					path += "/example"
				}
				assert.Equal(t, path, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				data := map[string]interface{}{c.Entity: remote}
				if r.Method == "DELETE" {
					if tc.status != 200 {
						w.WriteHeader(tc.status)
						w.Write([]byte(`{"message":"delete failed"}`))
					} else {
						w.Write([]byte(`{"status":"SUCCESS","data":true}`))
					}
					return
				}
				if r.Method == "GET" {
					if tc.status != 200 {
						w.WriteHeader(tc.status)
						w.Write([]byte(`{"code":"ENTITY_NOT_FOUND","message":"lookup failed"}`))
						return
					}
					if tc.name == "empty" {
						data = nil
					}
					if tc.name == "dataByName" {
						assert.Equal(t, "before", q.Get("searchTerm"))
						data = map[string]interface{}{"content": []interface{}{data}}
					}
				} else {
					var body map[string]map[string]interface{}
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					obj := body[c.Entity]
					assert.Equal(t, "after", obj["name"])
					assert.Equal(t, "example", obj["identifier"])
					if tc.name == "wrongUpdateIdentity" {
						obj["identifier"] = "wrong"
					}
					if tc.name == "autoImportExternallyCreated" || tc.name == "configuredComputed" {
						for k, v := range c.Preserved {
							if desired, ok := overrides[k]; ok {
								v = desired
							}
							assert.Equal(t, v, obj[k])
						}
					}
					if tc.name == "failedUpdate" {
						w.WriteHeader(400)
						w.Write([]byte(`{"message":"failed"}`))
						return
					}
					data = map[string]interface{}{c.Entity: obj}
					if tc.name == "emptyCreateResponse" || tc.name == "emptyUpdateResponse" {
						data = nil
					}
				}
				json.NewEncoder(w).Encode(map[string]interface{}{"data": data, "status": "SUCCESS"})
			})
			defer func() { assert.Equal(t, tc.methods, strings.Join(calls, " ")) }()
			client := retryablehttp.NewClient()
			client.RetryMax = 0
			client.HTTPClient.Transport = localTransport{handler}
			session := &internal.Session{ImportStrategy: tc.strategy, PLClient: nextgen.NewAPIClient(&nextgen.Configuration{BasePath: "https://harness.invalid", HTTPClient: client, AccountId: "account", ApiKey: "local"})}
			ctx := context.Background()
			if tc.name == "manualImport" {
				d := schema.TestResourceDataRaw(t, c.Resource.Schema, nil)
				d.SetId(c.ImportID)
				importer := c.Resource.Importer
				var states []*schema.ResourceData
				var err error
				if importer.StateContext != nil {
					states, err = importer.StateContext(ctx, d, session)
				} else {
					states, err = importer.State(d, session)
				}
				require.NoError(t, err)
				require.Len(t, states, 1)
				require.Empty(t, c.Resource.ReadContext(ctx, states[0], session))
				require.Equal(t, "example", states[0].Id())
				require.Equal(t, "before", states[0].Get("name"))
				return
			}
			if strings.HasPrefix(tc.name, "data") {
				delete(cfg, "name")
				if tc.name == "dataInvalid" {
					delete(cfg, "identifier")
				}
				if tc.name == "dataByName" {
					delete(cfg, "identifier")
					cfg["name"] = "before"
				}
				d := schema.TestResourceDataRaw(t, c.DataSource.Schema, cfg)
				diags := c.DataSource.ReadContext(ctx, d, session)
				if tc.wantError != "" {
					require.True(t, diags.HasError())
					require.Contains(t, diags[0].Summary, tc.wantError)
					require.Empty(t, d.Id())
					return
				}
				require.False(t, diags.HasError(), "%v", diags)
				require.Equal(t, "example", d.Id())
				require.Equal(t, "before", d.Get("name"))
				return
			}
			if tc.name == "delete" || tc.name == "failedDelete" {
				d := schema.TestResourceDataRaw(t, c.Resource.Schema, cfg)
				d.SetId("example")
				diags := c.Resource.DeleteContext(ctx, d, session)
				if tc.name == "failedDelete" {
					require.True(t, diags.HasError())
					require.Equal(t, "example", d.Id())
				} else {
					require.Empty(t, diags)
					require.Empty(t, d.Id())
				}
				return
			}
			if tc.name == "tracked" || tc.name == "applyDiff" || tc.name == "failedUpdate" {
				d := schema.TestResourceDataRaw(t, c.Resource.Schema, cfg)
				if tc.name == "tracked" {
					d.SetId("example")
					require.Empty(t, c.Resource.UpdateContext(ctx, d, session))
					return
				}
				diags := c.Resource.CreateContext(ctx, d, session)
				require.True(t, diags.HasError())
				require.Empty(t, d.Id())
				if tc.name == "applyDiff" {
					require.Contains(t, diags[0].Summary, tc.wantError)
				}
				return
			}
			plan, err := c.Resource.SimpleDiff(ctx, nil, terraform.NewResourceConfigRaw(cfg), session)
			if tc.wantError != "" && tc.strategy == diff {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			state, diags := c.Resource.Apply(ctx, nil, plan, session)
			if tc.wantError != "" {
				require.True(t, diags.HasError())
				require.Contains(t, diags[0].Summary, tc.wantError)
				require.Nil(t, state)
				return
			}
			require.False(t, diags.HasError(), "%v", diags)
			require.Equal(t, "example", state.ID)
			require.Equal(t, "after", state.Attributes["name"])
			for k, v := range overrides {
				require.Equal(t, v, state.Attributes[k])
			}
		})
	}
}
