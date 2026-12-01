package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

// fakeDeleteGitops serves the three endpoints resourceGitopsAgentDelete can call: GET
// .../agents/{id} (live-role check), GET .../agents (sibling list), and DELETE .../agents/{id}.
type fakeDeleteGitops struct {
	mu           sync.Mutex
	requests     []recordedRequest
	getStatus    int
	getBody      string
	listStatus   int
	listBody     string
	deleteStatus int
	deleteBody   string
	server       *httptest.Server
}

func newFakeDeleteGitops(t *testing.T) *fakeDeleteGitops {
	t.Helper()
	f := &fakeDeleteGitops{
		getStatus:    http.StatusOK,
		getBody:      `{"identifier":"a1"}`,
		listStatus:   http.StatusOK,
		listBody:     `{"content":[]}`,
		deleteStatus: http.StatusOK,
		deleteBody:   `{"identifier":"a1"}`,
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, recordedRequest{r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("x-api-key"), r.Header.Get("Authorization"), ""})
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/gitops/api/v1/agents/a1":
			w.WriteHeader(f.getStatus)
			_, _ = w.Write([]byte(f.getBody))
		case r.Method == http.MethodGet && r.URL.Path == "/gitops/api/v1/agents":
			w.WriteHeader(f.listStatus)
			_, _ = w.Write([]byte(f.listBody))
		case r.Method == http.MethodDelete && r.URL.Path == "/gitops/api/v1/agents/a1":
			w.WriteHeader(f.deleteStatus)
			_, _ = w.Write([]byte(f.deleteBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeDeleteGitops) session() *internal.Session {
	hc := retryablehttp.NewClient()
	hc.RetryMax = 0
	return &internal.Session{
		AccountId: "acct",
		Endpoint:  f.server.URL,
		PLClient: nextgen.NewAPIClient(&nextgen.Configuration{
			AccountId:  "acct",
			BasePath:   f.server.URL,
			ApiKey:     "test-api-key",
			HTTPClient: hc,
		}),
	}
}

func (f *fakeDeleteGitops) methodCount(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.Method == method {
			n++
		}
	}
	return n
}

func (f *fakeDeleteGitops) count(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

func deleteResourceData(t *testing.T, attrs map[string]interface{}) *schema.ResourceData {
	t.Helper()
	base := map[string]interface{}{
		"identifier": "a1",
		"org_id":     "default",
		"project_id": "proj",
		"type":       "MANAGED_ARGO_PROVIDER",
	}
	for k, v := range attrs {
		base[k] = v
	}
	return schema.TestResourceDataRaw(t, ResourceGitopsAgent().Schema, base)
}

// A non-DR agent must skip the live-PRIMARY guard entirely and go straight to Delete.
func TestDelete_NonDrAgent(t *testing.T) {
	f := newFakeDeleteGitops(t)
	d := deleteResourceData(t, nil)

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, 1, f.methodCount(http.MethodDelete))
	require.Equal(t, 0, f.methodCount(http.MethodGet), "non-DR delete must not perform the live-role check")

	for _, req := range f.requests {
		if req.Method == http.MethodDelete {
			require.NotContains(t, req.Query, "drIdentifier")
		}
	}
}

// A SECONDARY node's own delete must skip the guard (which only protects a live PRIMARY) and
// still send its disaster_recovery_identifier to Delete so the server can tell siblings apart.
func TestDelete_SecondaryNode_GuardSkipped(t *testing.T) {
	f := newFakeDeleteGitops(t)
	d := deleteResourceData(t, map[string]interface{}{
		"disaster_recovery_identifier": "a1-secondary",
		"disaster_recovery_type":       "SECONDARY",
		"disaster_recovery_live_type":  "SECONDARY",
	})

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, 1, f.methodCount(http.MethodDelete))
	require.Equal(t, 0, f.methodCount(http.MethodGet), "deleting a SECONDARY must not trigger the live-PRIMARY guard")

	for _, req := range f.requests {
		if req.Method == http.MethodDelete {
			require.Equal(t, []string{"a1-secondary"}, req.Query["drIdentifier"])
		}
	}
}

// A live PRIMARY with no SECONDARY sibling must pass the guard and proceed to Delete.
func TestDelete_PrimaryNode_NoLiveSecondary_DeleteProceeds(t *testing.T) {
	f := newFakeDeleteGitops(t)
	f.getBody = `{"identifier":"a1","disasterRecoveryNode":{"identifier":"a1-primary","type":"PRIMARY"}}`
	f.listBody = `{"content":[{"disasterRecoveryNode":{"identifier":"a1-primary","type":"PRIMARY"}}]}`
	d := deleteResourceData(t, map[string]interface{}{
		"disaster_recovery_identifier": "a1-primary",
		"disaster_recovery_type":       "PRIMARY",
		"disaster_recovery_live_type":  "PRIMARY",
	})

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, 1, f.count(http.MethodGet, "/gitops/api/v1/agents/a1"))
	require.Equal(t, 1, f.count(http.MethodGet, "/gitops/api/v1/agents"))
	require.Equal(t, 1, f.methodCount(http.MethodDelete))

	for _, req := range f.requests {
		if req.Method == http.MethodGet && req.Path == "/gitops/api/v1/agents" {
			require.Equal(t, []string{"true"}, req.Query["includeSecondary"])
			require.NotContains(t, req.Query, "drIdentifier", "the per-node drIdentifier must not be sent to the sibling List or it returns only this node")
		}
	}
}

// A live PRIMARY with a live SECONDARY sibling must be blocked — the Delete API must never be called.
func TestDelete_PrimaryNode_WithLiveSecondarySibling_Blocked(t *testing.T) {
	f := newFakeDeleteGitops(t)
	f.getBody = `{"identifier":"a1","disasterRecoveryNode":{"identifier":"a1-primary","type":"PRIMARY"}}`
	f.listBody = `{"content":[{"disasterRecoveryNode":{"identifier":"a1-primary","type":"PRIMARY"}},{"disasterRecoveryNode":{"identifier":"a1-secondary","type":"SECONDARY"}}]}`
	d := deleteResourceData(t, map[string]interface{}{
		"disaster_recovery_identifier": "a1-primary",
		"disaster_recovery_type":       "PRIMARY",
		"disaster_recovery_live_type":  "PRIMARY",
	})

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.True(t, diags.HasError())
	require.Contains(t, diags[0].Summary, "cannot delete live PRIMARY node")
	require.Equal(t, 0, f.methodCount(http.MethodDelete), "delete must not be called once the guard blocks")
}

// A hard API error on the live-role check must surface and must not fall through to Delete.
func TestDelete_PrimaryNode_GetApiError(t *testing.T) {
	f := newFakeDeleteGitops(t)
	f.getStatus = http.StatusInternalServerError
	d := deleteResourceData(t, map[string]interface{}{
		"disaster_recovery_identifier": "a1-primary",
		"disaster_recovery_type":       "PRIMARY",
		"disaster_recovery_live_type":  "PRIMARY",
	})

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.True(t, diags.HasError())
	require.Equal(t, 0, f.methodCount(http.MethodDelete))
}

// A hard API error on the sibling List must surface and must not fall through to Delete.
func TestDelete_PrimaryNode_ListApiError(t *testing.T) {
	f := newFakeDeleteGitops(t)
	f.getBody = `{"identifier":"a1","disasterRecoveryNode":{"identifier":"a1-primary","type":"PRIMARY"}}`
	f.listStatus = http.StatusInternalServerError
	d := deleteResourceData(t, map[string]interface{}{
		"disaster_recovery_identifier": "a1-primary",
		"disaster_recovery_type":       "PRIMARY",
		"disaster_recovery_live_type":  "PRIMARY",
	})

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.True(t, diags.HasError())
	require.Equal(t, 0, f.methodCount(http.MethodDelete))
}

// A hard API error from Delete itself must surface as a diagnostic.
func TestDelete_ApiError(t *testing.T) {
	f := newFakeDeleteGitops(t)
	f.deleteStatus = http.StatusInternalServerError
	d := deleteResourceData(t, nil)

	diags := resourceGitopsAgentDelete(context.Background(), d, f.session())
	require.True(t, diags.HasError())
}
