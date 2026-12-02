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
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

// fakeDrPromotionGitops serves the two endpoints resourceGitopsAgentDrPromotionCreate calls:
// PATCH .../primaryNode (SetPrimaryNode) and GET .../agents/{id} (the post-promotion poll).
type fakeDrPromotionGitops struct {
	mu       sync.Mutex
	getCalls int
	// primaryAfterCall reports the currently-PRIMARY dr_identifier for the Nth GET (1-indexed).
	// Once the slice is exhausted, the last entry is reused.
	primaryAfterCall []string
	getStatus        int
	server           *httptest.Server
}

func newFakeDrPromotionGitops(t *testing.T, primaryAfterCall []string) *fakeDrPromotionGitops {
	t.Helper()
	f := &fakeDrPromotionGitops{primaryAfterCall: primaryAfterCall, getStatus: http.StatusOK}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/gitops/api/v1/agents/a1/primaryNode":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"identifier":"a1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/gitops/api/v1/agents/a1":
			f.mu.Lock()
			f.getCalls++
			idx := f.getCalls - 1
			if idx >= len(f.primaryAfterCall) {
				idx = len(f.primaryAfterCall) - 1
			}
			current := f.primaryAfterCall[idx]
			status := f.getStatus
			f.mu.Unlock()
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"identifier":"a1","disasterRecoveryNode":{"identifier":"` + current + `"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeDrPromotionGitops) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getCalls
}

func (f *fakeDrPromotionGitops) session() *internal.Session {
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

func drPromotionConfig() *terraform.ResourceConfig {
	return terraform.NewResourceConfigRaw(map[string]interface{}{
		"agent_id":      "a1",
		"dr_identifier": "nodeb",
		"org_id":        "default",
		"project_id":    "proj",
	})
}

// The server can report promotion as complete asynchronously: the first Get right after
// SetPrimaryNode may still show the old PRIMARY. Create must poll until the targeted node is
// actually reported PRIMARY instead of trusting a single immediate Read.
func TestCreate_PollsUntilTargetNodeIsReportedPrimary(t *testing.T) {
	f := newFakeDrPromotionGitops(t, []string{"nodea", "nodea", "nodeb"})
	r := ResourceGitopsAgentDrPromotion()
	diff, err := r.Diff(context.Background(), nil, drPromotionConfig(), f.session())
	require.NoError(t, err)
	require.NotNil(t, diff)

	out, diags := r.Apply(context.Background(), nil, diff, f.session())
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "nodeb", out.Attributes["current_primary"])
	require.GreaterOrEqual(t, f.callCount(), 3, "expected Create to retry the Get until the target node is PRIMARY")
}

// A hard API error while polling must fail immediately, not retry until the timeout.
func TestCreate_PollErrorIsNotRetryable(t *testing.T) {
	f := newFakeDrPromotionGitops(t, []string{"nodea"})
	f.getStatus = http.StatusInternalServerError
	r := ResourceGitopsAgentDrPromotion()
	diff, err := r.Diff(context.Background(), nil, drPromotionConfig(), f.session())
	require.NoError(t, err)
	require.NotNil(t, diff)

	_, diags := r.Apply(context.Background(), nil, diff, f.session())
	require.True(t, diags.HasError())
	require.Equal(t, 1, f.callCount(), "a hard API error must not be retried")
}
