package policyset

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// fakePolicyMgmt is a minimal policy-mgmt API. Like the real service, it answers 404 when a linked
// policy identifier is not found, which here means any identifier without the "account." prefix.
type fakePolicyMgmt struct {
	mu      sync.Mutex
	created bool
	linked  []string
	// createStatus, when set, is returned by the create call instead of 201.
	createStatus int
	// findNotFound makes the GET after a successful update answer 404.
	findNotFound bool
}

func (f *fakePolicyMgmt) handler(updateStatus func(policies []string) (int, string)) http.Handler {
	policySetJSON := func() string {
		linked := make([]map[string]string, 0, len(f.linked))
		for _, id := range f.linked {
			linked = append(linked, map[string]string{"identifier": strings.TrimPrefix(id, "account."), "severity": "warning"})
		}
		b, _ := json.Marshal(map[string]interface{}{
			"identifier": "ps1", "name": "ps1", "action": "onrun", "type": "pipeline",
			"enabled": false, "org_id": "org1", "description": "d", "policies": linked,
		})
		return string(b)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/policysets"):
			if f.createStatus != 0 {
				w.WriteHeader(f.createStatus)
				_, _ = io.WriteString(w, `{"name":"NotFound","message":"organization 'org1' not found"}`)
				return
			}
			f.created = true
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, policySetJSON())
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/policysets/ps1"):
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Policies []struct {
					Identifier string `json:"identifier"`
				} `json:"policies"`
			}
			_ = json.Unmarshal(body, &req)
			ids := []string{}
			for _, p := range req.Policies {
				ids = append(ids, p.Identifier)
			}
			status, msg := updateStatus(ids)
			if status != http.StatusNoContent {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, msg)
				return
			}
			f.linked = ids
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/policysets/ps1"):
			if !f.created || f.findNotFound {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"name":"NotFound","message":"policyset identifier 'ps1' not found"}`)
				return
			}
			_, _ = io.WriteString(w, policySetJSON())
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
}

func notFoundUnlessAccountPrefixed(ids []string) (int, string) {
	for _, id := range ids {
		if !strings.HasPrefix(id, "account.") {
			return http.StatusNotFound, `{"name":"NotFound","message":"policy identifier '` + id + `' not found"}`
		}
	}
	return http.StatusNoContent, ""
}

func newTestSession(srv *httptest.Server) *internal.Session {
	return &internal.Session{
		AccountId: "acc",
		Endpoint:  srv.URL,
		PLClient:  &nextgen.APIClient{ApiKey: "key"},
	}
}

func newPolicysetData(t *testing.T, policyID string) *schema.ResourceData {
	t.Helper()
	return schema.TestResourceDataRaw(t, ResourcePolicyset().Schema, map[string]interface{}{
		"identifier":  "ps1",
		"name":        "ps1",
		"org_id":      "org1",
		"type":        "pipeline",
		"action":      "onrun",
		"description": "d",
		"policy_references": []interface{}{
			map[string]interface{}{"identifier": policyID, "severity": "warning"},
		},
	})
}

// A bare identifier for an account-scope policy makes the API answer 404 on the update call. The
// provider must report that as an error and keep the new policy set in state (so Terraform taints
// it), not clear the ID and return success.
func TestPolicysetCreateBareCrossScopeReference(t *testing.T) {
	fake := &fakePolicyMgmt{}
	srv := httptest.NewServer(fake.handler(notFoundUnlessAccountPrefixed))
	defer srv.Close()

	d := newPolicysetData(t, "my_policy")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() {
		t.Fatalf("expected an error for a bare cross-scope reference, got none (id=%q)", d.Id())
	}
	got := diags[0].Summary
	for _, want := range []string{"policy identifier 'my_policy' not found", "account.<policy_id>"} {
		if !strings.Contains(got, want) {
			t.Errorf("error %q does not contain %q", got, want)
		}
	}
	if d.Id() != "ps1" {
		t.Errorf("id = %q, want %q so the created policy set is tracked and tainted", d.Id(), "ps1")
	}
	if !fake.created {
		t.Errorf("expected the policy set create call to have happened")
	}
}

func TestPolicysetCreateScopeQualifiedReference(t *testing.T) {
	fake := &fakePolicyMgmt{}
	srv := httptest.NewServer(fake.handler(notFoundUnlessAccountPrefixed))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}
	if d.Id() != "ps1" {
		t.Errorf("id = %q, want %q", d.Id(), "ps1")
	}
	if len(fake.linked) != 1 || fake.linked[0] != "account.my_policy" {
		t.Errorf("linked policies = %v, want [account.my_policy]", fake.linked)
	}
}

// Other failures keep their existing handling.
func TestPolicysetWriteErrorOtherStatusUnchanged(t *testing.T) {
	fake := &fakePolicyMgmt{}
	srv := httptest.NewServer(fake.handler(func([]string) (int, string) {
		return http.StatusBadRequest, `{"message":"policy set is invalid"}`
	}))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() || !strings.Contains(diags[0].Summary, "Bad Request: policy set is invalid") {
		t.Fatalf("diags = %v, want Bad Request error", diags)
	}
}

// A 404 on read still means the policy set was deleted outside Terraform, so it leaves state.
func TestPolicysetReadNotFoundStillRemovesFromState(t *testing.T) {
	fake := &fakePolicyMgmt{} // created=false so GET answers 404
	srv := httptest.NewServer(fake.handler(notFoundUnlessAccountPrefixed))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	d.SetId("ps1")
	diags := resourcePolicysetRead(context.Background(), d, newTestSession(srv))

	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}
	if d.Id() != "" {
		t.Errorf("id = %q, want empty so Terraform plans a re-create", d.Id())
	}
}

// A 404 on the create call has no linked policy to blame, so it is reported as is, without the scope
// hint, and nothing is tracked.
func TestPolicysetCreateNotFoundHasNoScopeHint(t *testing.T) {
	fake := &fakePolicyMgmt{createStatus: http.StatusNotFound}
	srv := httptest.NewServer(fake.handler(notFoundUnlessAccountPrefixed))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() || !strings.Contains(diags[0].Summary, "Not Found: organization 'org1' not found") {
		t.Fatalf("diags = %v, want a Not Found error with the API message", diags)
	}
	if strings.Contains(diags[0].Summary, "scope-qualified") {
		t.Errorf("create error %q must not carry the scope hint", diags[0].Summary)
	}
	if d.Id() != "" {
		t.Errorf("id = %q, want empty because nothing was created", d.Id())
	}
}

// The scope hint is only useful when policies were linked, so a 404 on an update that links none is
// reported without it.
func TestPolicysetUpdateNotFoundWithoutPoliciesHasNoScopeHint(t *testing.T) {
	fake := &fakePolicyMgmt{created: true}
	srv := httptest.NewServer(fake.handler(func([]string) (int, string) {
		return http.StatusNotFound, `{"message":"policyset identifier 'ps1' not found"}`
	}))
	defer srv.Close()

	d := schema.TestResourceDataRaw(t, ResourcePolicyset().Schema, map[string]interface{}{
		"identifier": "ps1", "name": "ps1", "org_id": "org1", "type": "pipeline", "action": "onrun",
	})
	d.SetId("ps1")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() || !strings.Contains(diags[0].Summary, "Not Found: policyset identifier 'ps1' not found") {
		t.Fatalf("diags = %v, want a Not Found error with the API message", diags)
	}
	if strings.Contains(diags[0].Summary, "scope-qualified") {
		t.Errorf("error %q must not carry the scope hint", diags[0].Summary)
	}
	if d.Id() != "ps1" {
		t.Errorf("id = %q, want it kept so the next refresh decides whether the policy set still exists", d.Id())
	}
}

// A 404 on the find after a successful update means the policy set vanished, not that a policy is
// missing, so it is reported without the scope hint.
func TestPolicysetFindAfterUpdateNotFoundHasNoScopeHint(t *testing.T) {
	fake := &fakePolicyMgmt{created: true, findNotFound: true}
	srv := httptest.NewServer(fake.handler(notFoundUnlessAccountPrefixed))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	d.SetId("ps1")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() || !strings.Contains(diags[0].Summary, "Not Found: policyset identifier 'ps1' not found") {
		t.Fatalf("diags = %v, want a Not Found error", diags)
	}
	if strings.Contains(diags[0].Summary, "scope-qualified") {
		t.Errorf("error %q must not carry the scope hint", diags[0].Summary)
	}
}

// A 400 whose body is not JSON keeps showing the raw body, as before the write-error handler existed.
func TestPolicysetWriteErrorBadRequestPlainTextBody(t *testing.T) {
	fake := &fakePolicyMgmt{}
	srv := httptest.NewServer(fake.handler(func([]string) (int, string) {
		return http.StatusBadRequest, "plain text failure"
	}))
	defer srv.Close()

	d := newPolicysetData(t, "account.my_policy")
	diags := resourcePolicysetCreateOrUpdate(context.Background(), d, newTestSession(srv))

	if !diags.HasError() || diags[0].Summary != "Bad Request: plain text failure" {
		t.Fatalf("diags = %v, want %q", diags, "Bad Request: plain text failure")
	}
}
