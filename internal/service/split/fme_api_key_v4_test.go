package split

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	splitsdk "github.com/harness/harness-go-sdk/harness/split"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const testLiveCredential = "live-sdk-credential-value"

func TestFMEAPIKeyIDRoundTrip(t *testing.T) {
	t.Parallel()
	scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}
	id := buildFMEAPIKeyID(scope, "my-key")
	if id != "org/proj/env-1/my-key" {
		t.Fatalf("id: %q", id)
	}
	gotScope, name, ok := parseFMEAPIKeyID(id)
	if !ok || gotScope != scope || name != "my-key" {
		t.Fatalf("parse: ok=%v scope=%+v name=%q", ok, gotScope, name)
	}
	// A legacy id is the live credential: no slashes, so it must never parse as name-based.
	for _, legacy := range []string{testLiveCredential, "a/b/c", "a//c/d", ""} {
		if _, _, ok := parseFMEAPIKeyID(legacy); ok {
			t.Fatalf("legacy id %q parsed as name-based", legacy)
		}
	}
}

func TestValidateFMEAPIKeyName(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"my-key", "server key 1", "a.b_c"} {
		if err := validateFMEAPIKeyName(ok); err != nil {
			t.Errorf("%q should be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a/b", "a%b", `a\b`} {
		if err := validateFMEAPIKeyName(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

type fakeV4Server struct {
	mu      sync.Mutex
	keys    map[string]string // name -> type
	deletes []string
	lastQ   map[string]string
}

func newFakeV4Server(t *testing.T) (*fakeV4Server, *splitsdk.APIClient) {
	t.Helper()
	f := &fakeV4Server{keys: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		q := r.URL.Query()
		f.lastQ = map[string]string{
			"account_id":              q.Get("account_id"),
			"organization_identifier": q.Get("organization_identifier"),
			"project_identifier":      q.Get("project_identifier"),
			"environment_id":          q.Get("environment_id"),
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == sdkAPIKeysV4Path:
			var body struct{ Name, Type string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, dup := f.keys[body.Name]; dup {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"detail":"duplicate"}`))
				return
			}
			f.keys[body.Name] = body.Type
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"entity":{"name":"` + body.Name + `","type":"` + body.Type + `","key":"` + testLiveCredential + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == sdkAPIKeysV4Path:
			type item struct {
				Name          string `json:"name"`
				Type          string `json:"type"`
				EnvironmentID string `json:"environmentId"`
			}
			items := []item{}
			for n, ty := range f.keys {
				items = append(items, item{n, ty, q.Get("environment_id")})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": items, "limit": 100, "offset": 0, "totalCount": len(items)})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, sdkAPIKeysV4Path+"/"):
			name := strings.TrimPrefix(r.URL.Path, sdkAPIKeysV4Path+"/")
			f.deletes = append(f.deletes, name)
			if _, ok := f.keys[name]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(f.keys, name)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	cfg := splitsdk.NewDefaultConfiguration()
	cfg.BasePath = srv.URL
	cfg.AccountId = "acct-1"
	return f, splitsdk.NewAPIClient(cfg)
}

func TestV4APIKeyLifecycle(t *testing.T) {
	t.Parallel()
	f, client := newFakeV4Server(t)
	ctx := context.Background()
	scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}

	key, err := v4CreateAPIKey(ctx, client, scope, "k1", "server_side")
	if err != nil || key != testLiveCredential {
		t.Fatalf("create: key=%q err=%v", key, err)
	}
	if f.keys["k1"] != "SERVER_SIDE" {
		t.Fatalf("type sent: %q", f.keys["k1"])
	}
	if f.lastQ["account_id"] != "acct-1" || f.lastQ["organization_identifier"] != "org" || f.lastQ["project_identifier"] != "proj" || f.lastQ["environment_id"] != "env-1" {
		t.Fatalf("scope query: %+v", f.lastQ)
	}
	if _, err := v4CreateAPIKey(ctx, client, scope, "k1", "server_side"); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("duplicate create should surface 409, got %v", err)
	}
	found, err := v4FindAPIKey(ctx, client, scope, "k1")
	if err != nil || found == nil || found.Type != "SERVER_SIDE" {
		t.Fatalf("find: %+v err=%v", found, err)
	}
	if missing, err := v4FindAPIKey(ctx, client, scope, "nope"); err != nil || missing != nil {
		t.Fatalf("find missing: %+v err=%v", missing, err)
	}
	if err := v4DeleteAPIKey(ctx, client, scope, "k1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := v4DeleteAPIKey(ctx, client, scope, "k1"); err != nil {
		t.Fatalf("delete of an already-gone key must succeed: %v", err)
	}
}

func fakeSessionWithSplitClient(t *testing.T, c *splitsdk.APIClient) *internal.Session {
	t.Helper()
	return &internal.Session{SplitClient: c}
}

func fmeKeyResourceData(t *testing.T, id string) *schema.ResourceData {
	t.Helper()
	d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{
		"org_id":         "org",
		"project_id":     "proj",
		"name":           "k1",
		"api_key_type":   "server_side",
		"environment_id": "env-1",
	})
	d.SetId(id)
	return d
}

// A key created by an earlier provider version has the live credential as id and key_id.
// Read must replace both with the name-based id so the credential leaves the id and key_id.
func TestFMEAPIKeyReadMigratesLegacyID(t *testing.T) {
	t.Parallel()
	f, client := newFakeV4Server(t)
	f.keys["k1"] = "SERVER_SIDE"
	meta := fakeSessionWithSplitClient(t, client)

	d := fmeKeyResourceData(t, testLiveCredential)
	_ = d.Set("key_id", testLiveCredential)
	if diags := resourceFMEApiKeyRead(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}
	want := "org/proj/env-1/k1"
	if d.Id() != want || d.Get("key_id").(string) != want {
		t.Fatalf("id=%q key_id=%q, want %q", d.Id(), d.Get("key_id"), want)
	}
	if strings.Contains(d.Id(), testLiveCredential) || strings.Contains(d.Get("key_id").(string), testLiveCredential) {
		t.Fatal("credential still present in id or key_id")
	}
}

func TestFMEAPIKeyReadRemovesDeletedKeyFromState(t *testing.T) {
	t.Parallel()
	_, client := newFakeV4Server(t)
	meta := fakeSessionWithSplitClient(t, client)
	d := fmeKeyResourceData(t, "org/proj/env-1/k1")
	if diags := resourceFMEApiKeyRead(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}
	if d.Id() != "" {
		t.Fatalf("expected id cleared for a key deleted outside Terraform, got %q", d.Id())
	}
}

func TestFMEAPIKeyCreateAndDeleteUseNameBasedID(t *testing.T) {
	t.Parallel()
	f, client := newFakeV4Server(t)
	meta := fakeSessionWithSplitClient(t, client)

	d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{
		"org_id": "org", "project_id": "proj", "name": "k1", "api_key_type": "server_side", "environment_id": "env-1",
	})
	if diags := resourceFMEApiKeyCreate(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("create: %v", diags)
	}
	if d.Id() != "org/proj/env-1/k1" || d.Get("key_id") != d.Id() {
		t.Fatalf("id=%q key_id=%q", d.Id(), d.Get("key_id"))
	}
	if strings.Contains(d.Id(), testLiveCredential) {
		t.Fatal("credential leaked into resource id")
	}
	if d.Get("api_key") != testLiveCredential {
		t.Fatalf("api_key not stored")
	}
	if diags := resourceFMEApiKeyDelete(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("delete: %v", diags)
	}
	if len(f.deletes) != 1 || f.deletes[0] != "k1" {
		t.Fatalf("delete must be by name, got %v", f.deletes)
	}
}

func TestFMEAPIKeyCreateRejectsInvalidName(t *testing.T) {
	t.Parallel()
	_, client := newFakeV4Server(t)
	meta := fakeSessionWithSplitClient(t, client)
	d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{
		"org_id": "org", "project_id": "proj", "name": "a/b", "api_key_type": "server_side", "environment_id": "env-1",
	})
	if diags := resourceFMEApiKeyCreate(context.Background(), d, meta); !diags.HasError() {
		t.Fatal("expected an error for a name containing '/'")
	}
}
