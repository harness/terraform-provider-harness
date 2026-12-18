package workspace_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/service/platform/workspace"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

// Verify the page size sent to the list API independently of the provider implementation.
const workspacePageSize = 100

type workspaceListTransport func(*http.Request) (*http.Response, error)

func (f workspaceListTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Exercise the Terraform schema and SDK together without a live Harness account.
func readWorkspacePages(t *testing.T, inputs map[string]interface{}, want url.Values, pages ...[]nextgen.IacmWorkspaceResourceSummary) *schema.ResourceData {
	t.Helper()
	cfg := nextgen.NewConfiguration()
	cfg.BasePath = "https://example.invalid"
	cfg.AccountId = "account"
	page := 0
	cfg.HTTPClient.HTTPClient.Transport = workspaceListTransport(func(r *http.Request) (*http.Response, error) {
		page++
		require.LessOrEqual(t, page, len(pages))
		require.Equal(t, "/iacm/api/orgs/org/projects/project/workspaces", r.URL.Path)
		require.Equal(t, "account", r.Header.Get("Harness-Account"))
		want.Set("page", strconv.Itoa(page))
		want.Set("limit", strconv.Itoa(workspacePageSize))
		require.Equal(t, want, r.URL.Query())
		body, err := json.Marshal(pages[page-1])
		require.NoError(t, err)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	})
	for key, value := range inputs {
		if list, ok := value.([]string); ok {
			raw := make([]interface{}, len(list))
			for i, v := range list {
				raw[i] = v
			}
			inputs[key] = raw
		}
	}
	inputs["org_id"] = "org"
	inputs["project_id"] = "project"
	ds := workspace.DataSourceWorkspaces()
	d := schema.TestResourceDataRaw(t, ds.Schema, inputs)
	diags := ds.ReadContext(t.Context(), d, &internal.Session{PLClient: nextgen.NewAPIClient(cfg)})
	require.Empty(t, diags)
	require.Equal(t, len(pages), page)
	return d
}

func TestDataSourceWorkspacesFilters(t *testing.T) {
	// Match the SDK's post-apply fixtures, including untagged workspace d.
	a := nextgen.IacmWorkspaceResourceSummary{Identifier: "a", Status: "active", Tags: map[string]string{"env": "prod", "team": "platform"}}
	b := nextgen.IacmWorkspaceResourceSummary{Identifier: "b", Status: "drifted", Tags: map[string]string{"env": "dev", "team": "sre"}}
	c := nextgen.IacmWorkspaceResourceSummary{Identifier: "c", Status: "inactive", Tags: map[string]string{"env": "prod", "region": "east"}}
	d := nextgen.IacmWorkspaceResourceSummary{Identifier: "d", Status: "inactive"}
	recovered, modified := b, c
	recovered.Status = "active"
	modified.Status = "apply_needed"

	type rows = []nextgen.IacmWorkspaceResourceSummary
	for _, tc := range []struct {
		name         string
		tags, status []string
		response     rows
	}{
		{"empty lists", []string{}, []string{}, rows{a, b, c, d}},
		{"bare key", []string{"team"}, nil, rows{a, b}},
		{"multiple keys", []string{"team", "region"}, nil, rows{a, b, c}},
		{"same key", []string{"env:prod", "env:dev"}, nil, rows{a, b, c}},
		{"mixed keys and values", []string{"team", "env:prod"}, nil, rows{a, b, c}},
		{"duplicate tags", []string{"team:sre", "team:sre"}, nil, rows{b}},
		{"reserved characters and case", []string{"env:PROD & QA+/%"}, nil, rows{}},
		{"active", nil, []string{"active"}, rows{a}},
		{"drifted", nil, []string{"drifted"}, rows{b}},
		{"after drift recovery", nil, []string{"active"}, rows{a, recovered}},
		{"modified configuration", nil, []string{"apply_needed"}, rows{modified}},
		{"inactive", nil, []string{"inactive"}, rows{c, d}},
		{"multiple statuses", nil, []string{"drifted", "active"}, rows{a, b}},
		{"combined", []string{"region", "team:sre"}, []string{"active", "drifted"}, rows{b}},
		{"disjoint", []string{"env:prod"}, []string{"drifted"}, rows{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := map[string]interface{}{"search_term": "test run"}
			want := url.Values{"searchTerm": {"test run"}}
			if tc.tags != nil {
				inputs["tags"] = tc.tags
			}
			if tc.status != nil {
				inputs["status"] = tc.status
			}
			if len(tc.tags) > 0 {
				want["tags"] = tc.tags
			}
			if len(tc.status) > 0 {
				want["status"] = tc.status
			}
			data := readWorkspacePages(t, inputs, want, tc.response)
			if len(tc.tags)+len(tc.status) == 0 {
				require.Equal(t, "org/project/test run", data.Id())
			} else {
				require.NotEqual(t, "org/project/test run", data.Id())
			}
			ids := data.Get("identifiers").([]interface{})
			items := data.Get("workspaces").([]interface{})
			require.Len(t, ids, len(tc.response))
			require.Len(t, items, len(tc.response))
			for i, ws := range tc.response {
				item := items[i].(map[string]interface{})
				require.Equal(t, ws.Identifier, ids[i])
				require.Equal(t, ws.Identifier, item["identifier"])
				require.Equal(t, ws.Status, item["status"])
				tags := item["tags"].(map[string]interface{})
				require.Len(t, tags, len(ws.Tags))
				for k, v := range ws.Tags {
					require.Equal(t, v, tags[k])
				}
			}
		})
	}
}

func TestDataSourceWorkspacesFiltersAcrossPages(t *testing.T) {
	first := make([]nextgen.IacmWorkspaceResourceSummary, workspacePageSize)
	for i := range first {
		first[i].Identifier = fmt.Sprintf("ws-%d", i)
	}
	last := []nextgen.IacmWorkspaceResourceSummary{{Identifier: "last"}}
	inputs := map[string]interface{}{"tags": []string{"team"}, "status": []string{"active"}}
	want := url.Values{"tags": {"team"}, "status": {"active"}}
	data := readWorkspacePages(t, inputs, want, first, last)
	require.Equal(t, "org/project/?status=active&tags=team", data.Id())
	require.Len(t, data.Get("identifiers"), len(first)+1)
	require.Equal(t, "last", data.Get(fmt.Sprintf("identifiers.%d", len(first))))
	require.Equal(t, "last", data.Get(fmt.Sprintf("workspaces.%d.identifier", len(first))))
}

func TestDataSourceWorkspacesExactPageSizes(t *testing.T) {
	for _, count := range []int{100, 200} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			rows := make([]nextgen.IacmWorkspaceResourceSummary, count)
			want := make([]interface{}, count)
			for i := range rows {
				rows[i].Identifier = fmt.Sprintf("ws-%03d", i)
				want[i] = rows[i].Identifier
			}
			pages := slices.Collect(slices.Chunk(rows, workspacePageSize))
			// An exact multiple requires one final request returning an empty array.
			pages = append(pages, []nextgen.IacmWorkspaceResourceSummary{})
			data := readWorkspacePages(t, map[string]interface{}{}, url.Values{}, pages...)
			require.Equal(t, want, data.Get("identifiers"))
			require.Len(t, data.Get("workspaces"), count)
		})
	}
}

func TestFindWorkspacesSecondPageError(t *testing.T) {
	cfg := nextgen.NewConfiguration()
	cfg.BasePath = "https://example.invalid"
	cfg.AccountId = "account"
	cfg.HTTPClient.RetryMax = 0
	first, err := json.Marshal(make([]nextgen.IacmWorkspaceResourceSummary, workspacePageSize))
	require.NoError(t, err)
	calls := 0
	cfg.HTTPClient.HTTPClient.Transport = workspaceListTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.LessOrEqual(t, calls, 2)
		require.Equal(t, strconv.Itoa(calls), r.URL.Query().Get("page"))
		status, body := http.StatusOK, first
		if calls == 2 {
			status, body = http.StatusBadRequest, []byte(`{"message":"invalid page"}`)
		}
		return &http.Response{
			StatusCode: status, Status: http.StatusText(status),
			Header: http.Header{"Content-Type": {"application/json"}},
			Body:   io.NopCloser(bytes.NewReader(body)),
		}, nil
	})
	ds := workspace.DataSourceWorkspaces()
	d := schema.TestResourceDataRaw(t, ds.Schema, map[string]interface{}{"org_id": "org", "project_id": "project"})
	diags := ds.ReadContext(t.Context(), d, &internal.Session{PLClient: nextgen.NewAPIClient(cfg)})
	require.Equal(t, 2, calls)
	require.True(t, diags.HasError())
	require.Contains(t, diags[0].Summary, "list workspaces page 2")
	require.Empty(t, d.Id())
	require.Empty(t, d.Get("identifiers"))
	require.Empty(t, d.Get("workspaces"))
}

// No network or CLI required. Exercise step ordering independently of Go's
// test selection order and verify the recovery-only prerequisite.
func TestWorkspaceFilterLifecycleSteps(t *testing.T) {
	for _, tc := range []struct {
		name           string
		selected, want []workspaceFilterPhase
	}{
		{"initial", []workspaceFilterPhase{initialWorkspaces}, []workspaceFilterPhase{initialWorkspaces}},
		{"recovery alone", []workspaceFilterPhase{afterRecovery}, []workspaceFilterPhase{afterDrift, afterRecovery}},
		{"configuration alone", []workspaceFilterPhase{afterVersionChange}, []workspaceFilterPhase{afterVersionChange}},
		{"shuffled", []workspaceFilterPhase{afterRecovery, afterVersionChange, afterDrift, initialWorkspaces, afterDrift}, []workspaceFilterPhase{initialWorkspaces, afterDrift, afterRecovery, afterVersionChange}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := workspaceFilterRun{}
			for i, phase := range tc.selected {
				run.cases = append(run.cases, &workspaceFilterCase{name: string(rune('A' + i)), phase: phase})
			}
			var prepared []workspaceFilterPhase
			checked := map[string]int{}
			steps := run.steps(filterScope{org: "org", project: "project"}, "runprefix", func(phase workspaceFilterPhase) {
				prepared = append(prepared, phase)
			}, func(c *workspaceFilterCase, _ *terraform.State) {
				require.Equal(t, c.phase, prepared[len(prepared)-1])
				checked[c.name]++
			})
			for _, step := range steps {
				require.Contains(t, step.Config, `data "harness_platform_workspaces"`)
				require.Contains(t, step.Config, `search_term = "runprefix"`)
				require.NotContains(t, step.Config, `resource "`)
				step.PreConfig()
				require.NoError(t, step.Check(nil))
			}
			require.Equal(t, tc.want, prepared)
			for _, c := range run.cases {
				require.Equal(t, 1, checked[c.name])
			}
		})
	}
}

// Pass SDK responses through the real provider read and the acceptance
// assertions. A matching identifier alone must not hide stale status or tags.
func TestWorkspaceFilterLifecycleState(t *testing.T) {
	fixture := &workspaceFilterResources{
		workspaceFilterFixture: &workspaceFilterFixture{prefix: "run"},
		tags:                   map[string]map[string]string{"run-node-b": {"team": "sre"}, "run-node-d": {}, "run-node-c": {"region": "east"}},
	}
	for _, tc := range []struct {
		name, suffix, status, body string
		phase                      workspaceFilterPhase
	}{
		{"drift", "b", "drifted", `[{"identifier":"run-node-b","name":"run-ServiceA Worker","status":"drifted","tags":{"team":"sre"}}]`, afterDrift},
		{"recovery", "b", "active", `[{"identifier":"run-node-b","name":"run-ServiceA Worker","status":"active","tags":{"team":"sre"}}]`, afterRecovery},
		{"untagged", "d", "inactive", `[{"identifier":"run-node-d","name":"run-ServiceB Worker","status":"inactive"}]`, initialWorkspaces},
		{"version change", "c", "apply_needed", `[{"identifier":"run-node-c","name":"run-ServiceB API","status":"apply_needed","tags":{"region":"east"}}]`, afterVersionChange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := nextgen.NewConfiguration()
			cfg.BasePath = "https://example.invalid"
			cfg.AccountId = "account"
			cfg.HTTPClient.HTTPClient.Transport = workspaceListTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, tc.status, req.URL.Query().Get("status"))
				require.Equal(t, "run", req.URL.Query().Get("searchTerm"))
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			ds := workspace.DataSourceWorkspaces()
			d := schema.TestResourceDataRaw(t, ds.Schema, map[string]interface{}{"org_id": "org", "project_id": "project", "search_term": "run", "status": []interface{}{tc.status}})
			require.Empty(t, ds.ReadContext(t.Context(), d, &internal.Session{PLClient: nextgen.NewAPIClient(cfg)}))
			state := terraform.NewState()
			state.RootModule().Resources["data.harness_platform_workspaces.Filter"] = &terraform.ResourceState{Primary: d.State()}
			check := workspaceFilterCase{name: "Filter", phase: tc.phase, matches: []string{tc.suffix}}.check(fixture)
			require.NoError(t, check(state))
			attrs := state.RootModule().Resources["data.harness_platform_workspaces.Filter"].Primary.Attributes
			require.Equal(t, tc.status, attrs["workspaces.0.status"])
			if tc.suffix == "b" {
				attrs["workspaces.0.tags.team"] = "wrong"
				require.Error(t, check(state))
				attrs["workspaces.0.tags.team"] = "sre"
			}
			attrs["workspaces.0.status"] = "unexpected"
			require.Error(t, check(state))
		})
	}
}

// Reproduce a timed-out drift poll without waiting for a real pipeline.
func TestWorkspaceFilterLifecyclePollRetry(t *testing.T) {
	t.Setenv("HARNESS_ACCOUNT_ID", "acct")
	t.Setenv(filterOrgEnv, "org")
	t.Setenv(filterProjectEnv, "project")
	scope, err := filterScopeFromEnv()
	require.NoError(t, err)
	cfg := nextgen.NewConfiguration()
	cfg.BasePath = "https://app.harness.io/gateway"
	scope.configureHTTP(cfg.HTTPClient)
	cfg.HTTPClient.RetryWaitMin = 0
	calls := 0
	cfg.HTTPClient.HTTPClient.Transport = filterTransport{scope, workspaceListTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/gateway/pipeline/api/pipelines/execution/run", req.URL.Path)
		if calls == 1 {
			return nil, context.DeadlineExceeded
		}
		return &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":{"pipelineExecutionSummary":{"status":"Success"}}}`))}, nil
	})}
	result, _, err := nextgen.NewAPIClient(cfg).ExecutionDetailsApi.GetExecutionDetail(t.Context(), "acct", "org", "project", "run", nil)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	require.NotNil(t, result.Data)
	require.NotNil(t, result.Data.PipelineExecutionSummary)
	require.Equal(t, "Success", result.Data.PipelineExecutionSummary.Status)
}

func TestWorkspaceFilterLifecycleRetryLimits(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		status       int
		err          error
		attempts     int
	}{
		{"cleanup timeout", "DELETE", 0, context.DeadlineExceeded, 3},
		{"cleanup unavailable", "DELETE", 503, nil, 3},
		{"read EOF", "GET", 0, io.EOF, 3},
		{"read rate limited", "GET", 429, nil, 3},
		{"permission denied", "GET", 403, nil, 1},
		{"missing variable", "GET", 404, nil, 1},
		{"scope rejected", "GET", 0, fmt.Errorf("blocked test scope"), 1},
		{"pipeline start timeout", "POST", 0, context.DeadlineExceeded, 1},
		{"create unavailable", "POST", 503, nil, 1},
		{"variable update EOF", "PUT", 0, io.EOF, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := retryablehttp.NewClient()
			filterScope{}.configureHTTP(c)
			c.RetryWaitMin = 0
			calls := 0
			c.HTTPClient.Transport = workspaceListTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{Request: req, StatusCode: tc.status, Body: http.NoBody}, nil
			})
			req, err := retryablehttp.NewRequestWithContext(t.Context(), tc.method, "https://example.invalid", nil)
			require.NoError(t, err)
			resp, err := c.Do(req)
			if resp != nil {
				resp.Body.Close()
			}
			require.Equal(t, tc.attempts, calls)
			if tc.err != nil || tc.attempts > 1 {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
