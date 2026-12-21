package split

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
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
			if got := r.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("create Content-Type=%q, want application/json", got)
			}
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

func newFMEAPIKeyTestClient(t *testing.T, handler http.Handler) *splitsdk.APIClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := splitsdk.NewDefaultConfiguration()
	cfg.BasePath = srv.URL
	cfg.AccountId = "acct-1"
	return splitsdk.NewAPIClient(cfg)
}

func checkFMEAPIKeyImport(t *testing.T, client *splitsdk.APIClient, importID, wantType string) {
	t.Helper()
	d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{})
	d.SetId(importID)
	imported, err := resourceFMEApiKeyImport(context.Background(), d, fakeSessionWithSplitClient(t, client))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(imported) != 1 || imported[0] != d {
		t.Fatalf("expected the imported resource data, got %v", imported)
	}
	if d.Id() != "org/proj/env-1/k1" || d.Get("key_id") != "org/proj/env-1/k1" {
		t.Fatalf("id=%q key_id=%q", d.Id(), d.Get("key_id"))
	}
	if d.Get("org_id") != "org" || d.Get("project_id") != "proj" || d.Get("environment_id") != "env-1" {
		t.Fatalf("scope was not imported: org=%q project=%q env=%q", d.Get("org_id"), d.Get("project_id"), d.Get("environment_id"))
	}
	if d.Get("name") != "k1" || d.Get("api_key_type") != wantType {
		t.Fatalf("name=%q type=%q, want k1/%s", d.Get("name"), d.Get("api_key_type"), wantType)
	}
}

func TestFMEAPIKeyImportFormats(t *testing.T) {
	t.Run("name based", func(t *testing.T) {
		f, client := newFakeV4Server(t)
		f.keys["k1"] = "SERVER_SIDE"
		checkFMEAPIKeyImport(t, client, "org/proj/env-1/k1", "server_side")
	})

	t.Run("legacy six segment", func(t *testing.T) {
		client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("six-segment import must not require an API request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		checkFMEAPIKeyImport(t, client, "org/proj/env-1/client_side/k1/legacy-credential", "client_side")
	})

	t.Run("legacy three segment", func(t *testing.T) {
		client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != splitAPIKeysPath+"/legacy-credential" {
				t.Errorf("unexpected metadata request: %s %s", r.Method, r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"k1","apiKeyType":"server_side","environments":[{"id":"env-1"}]}`))
		}))
		checkFMEAPIKeyImport(t, client, "org/proj/legacy-credential", "server_side")
	})
}

func TestFMEAPIKeyImportErrors(t *testing.T) {
	tests := []struct {
		name           string
		id             string
		metadataStatus int
		want           string
	}{
		{name: "wrong segment count", id: "org/proj", want: "got 2 segments"},
		{name: "empty name based segment", id: "org/proj/env-1/", want: "with no empty segment"},
		{name: "name not found", id: "org/proj/env-1/missing", want: "no SDK API key with that name"},
		{name: "invalid legacy type", id: "org/proj/env-1/admin/k1/legacy-credential", want: "api_key_type must be server_side or client_side"},
		{name: "legacy metadata unavailable", id: "org/proj/legacy-credential", metadataStatus: http.StatusNotFound, want: "could not read key metadata"},
		{name: "legacy metadata API error", id: "org/proj/legacy-credential", metadataStatus: http.StatusBadRequest, want: "api key metadata: 400"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == sdkAPIKeysV4Path {
					_, _ = w.Write([]byte(`{"data":[],"limit":100,"offset":0,"totalCount":0}`))
					return
				}
				status := tc.metadataStatus
				if status == 0 {
					status = http.StatusNotFound
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"detail":"metadata unavailable"}`))
			}))
			d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{})
			d.SetId(tc.id)
			_, err := resourceFMEApiKeyImport(context.Background(), d, fakeSessionWithSplitClient(t, client))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want substring %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "legacy-credential") {
				t.Fatalf("import error leaks the legacy credential: %v", err)
			}
		})
	}
}

func TestFMEAPIKeyLegacyImportNeverLeaksCredential(t *testing.T) {
	const credential = "super-secret-legacy-credential"
	t.Run("server echoes credential in error body", func(t *testing.T) {
		client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"detail":"bad key ` + credential + `"}`))
		}))
		d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{})
		d.SetId("org/proj/" + credential)
		_, err := resourceFMEApiKeyImport(context.Background(), d, fakeSessionWithSplitClient(t, client))
		if err == nil || !strings.Contains(err.Error(), "api key metadata: 400") {
			t.Fatalf("expected metadata API error, got %v", err)
		}
		if strings.Contains(err.Error(), credential) {
			t.Fatalf("error leaks credential: %v", err)
		}
	})
	t.Run("transport error echoes request URL", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		srv.Close()
		client.BasePath = srv.URL
		d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{})
		d.SetId("org/proj/" + credential)
		_, err := resourceFMEApiKeyImport(context.Background(), d, fakeSessionWithSplitClient(t, client))
		if err == nil {
			t.Fatal("expected a transport error")
		}
		if strings.Contains(err.Error(), credential) {
			t.Fatalf("transport error leaks credential: %v", err)
		}
	})
	t.Run("metadata unavailable", func(t *testing.T) {
		client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		d := schema.TestResourceDataRaw(t, ResourceFMEApiKey().Schema, map[string]interface{}{})
		d.SetId("org/proj/" + credential)
		_, err := resourceFMEApiKeyImport(context.Background(), d, fakeSessionWithSplitClient(t, client))
		if err == nil || strings.Contains(err.Error(), credential) || !strings.Contains(err.Error(), "org/proj/"+fmeRedactedSecret) {
			t.Fatalf("expected redacted error, got %v", err)
		}
	})
}

func TestRedactFMESecretKeepsCause(t *testing.T) {
	cause := context.Canceled
	err := redactFMESecret(fmt.Errorf("get /keys/abc123: %w", cause), "abc123")
	if strings.Contains(err.Error(), "abc123") || !errors.Is(err, cause) {
		t.Fatalf("redaction must hide the secret and keep the cause: %v", err)
	}
	if redactFMESecret(nil, "x") != nil {
		t.Fatal("nil error must stay nil")
	}
}

func TestV4DeleteAPIKeyNotFoundIsAmbiguous(t *testing.T) {
	scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}
	tests := []struct {
		name    string
		list    func(w http.ResponseWriter)
		wantErr string
	}{
		{name: "key absent from list is gone", list: func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"data":[],"limit":100,"offset":0,"totalCount":0}`))
		}},
		{name: "v4 gates off hides list as 404", list: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
		}, wantErr: "could not be confirmed gone"},
		{name: "key still listed", list: func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"data":[{"name":"k1","type":"SERVER_SIDE","environmentId":"env-1"}],"limit":100,"offset":0,"totalCount":1}`))
		}, wantErr: "sdk api key delete: 404"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				tc.list(w)
			}))
			err := v4DeleteAPIKey(context.Background(), client, scope, "k1")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error=%v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestParseSplitAPIKeyMetadataJSONMalformed(t *testing.T) {
	_, _, _, ok, err := parseSplitAPIKeyMetadataJSON([]byte(`{`))
	if err == nil || ok {
		t.Fatalf("malformed metadata: ok=%v err=%v, want a decode error", ok, err)
	}
}

func callV4APIKeyOperation(ctx context.Context, client *splitsdk.APIClient, scope fmeAPIKeyScope, operation string) error {
	switch operation {
	case "create":
		_, err := v4CreateAPIKey(ctx, client, scope, "k1", "server_side")
		return err
	case "list":
		_, err := v4FindAPIKey(ctx, client, scope, "k1")
		return err
	case "delete":
		return v4DeleteAPIKey(ctx, client, scope, "k1")
	default:
		panic("unknown v4 API key test operation: " + operation)
	}
}

func TestV4APIKeyResponseErrors(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		method    string
		path      string
		status    int
		body      string
		want      string
	}{
		{name: "create malformed response", operation: "create", method: http.MethodPost, path: sdkAPIKeysV4Path, status: http.StatusCreated, body: `{`, want: "decode response"},
		{name: "create missing credential", operation: "create", method: http.MethodPost, path: sdkAPIKeysV4Path, status: http.StatusCreated, body: `{"entity":{"name":"k1","type":"SERVER_SIDE"}}`, want: "no entity.key"},
		{name: "create rejected once", operation: "create", method: http.MethodPost, path: sdkAPIKeysV4Path, status: http.StatusConflict, body: `{"detail":"duplicate"}`, want: "409 Conflict"},
		{name: "list malformed response", operation: "list", method: http.MethodGet, path: sdkAPIKeysV4Path, status: http.StatusOK, body: `[`, want: "decode response"},
		{name: "list rejected", operation: "list", method: http.MethodGet, path: sdkAPIKeysV4Path, status: http.StatusBadRequest, body: `{"detail":"bad scope"}`, want: "400 Bad Request"},
		{name: "delete rejected", operation: "delete", method: http.MethodDelete, path: sdkAPIKeysV4Path + "/k1", status: http.StatusBadRequest, body: `{"detail":"bad name"}`, want: "400 Bad Request"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request=%s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}
			err := callV4APIKeyOperation(context.Background(), client, scope, tc.operation)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want substring %q", err, tc.want)
			}
			if attempts.Load() != 1 {
				t.Fatalf("attempts=%d, want 1 for a non-retryable response", attempts.Load())
			}
		})
	}
}

func TestV4APIKeyCancellation(t *testing.T) {
	for _, operation := range []string{"create", "list", "delete"} {
		t.Run(operation, func(t *testing.T) {
			var attempts atomic.Int32
			client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}
			err := callV4APIKeyOperation(ctx, client, scope, operation)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error=%v, want context.Canceled", err)
			}
			if attempts.Load() != 0 {
				t.Fatalf("server received %d requests for an already-cancelled context", attempts.Load())
			}
		})
	}
}

func TestV4FindAPIKeyPaginatesAndMatchesEnvironment(t *testing.T) {
	var offsetsMu sync.Mutex
	var offsets []string
	client := newFMEAPIKeyTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != sdkAPIKeysV4Path {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("limit=%q, want 100", r.URL.Query().Get("limit"))
		}
		offset := r.URL.Query().Get("offset")
		offsetsMu.Lock()
		offsets = append(offsets, offset)
		offsetsMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch offset {
		case "0":
			items := make([]v4SDKAPIKey, 0, 100)
			items = append(items, v4SDKAPIKey{Name: "target", Type: "CLIENT_SIDE", EnvironmentID: "other-env"})
			for i := 1; i < 100; i++ {
				items = append(items, v4SDKAPIKey{Name: fmt.Sprintf("other-%03d", i), Type: "SERVER_SIDE", EnvironmentID: "env-1"})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": items, "limit": 100, "offset": 0, "totalCount": 101})
		case "100":
			items := []v4SDKAPIKey{{Name: "target", Type: "SERVER_SIDE", EnvironmentID: "env-1"}}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": items, "limit": 100, "offset": 100, "totalCount": 101})
		default:
			t.Errorf("unexpected offset %q", offset)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	scope := fmeAPIKeyScope{OrgID: "org", ProjectID: "proj", EnvironmentID: "env-1"}
	found, err := v4FindAPIKey(context.Background(), client, scope, "target")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if found == nil || found.Name != "target" || found.Type != "SERVER_SIDE" || found.EnvironmentID != "env-1" {
		t.Fatalf("found=%+v", found)
	}
	offsetsMu.Lock()
	gotOffsets := append([]string(nil), offsets...)
	offsetsMu.Unlock()
	if len(gotOffsets) != 2 || gotOffsets[0] != "0" || gotOffsets[1] != "100" {
		t.Fatalf("offsets=%v; want [0 100]", gotOffsets)
	}
}

func TestFMEAPIKeySchemaContract(t *testing.T) {
	t.Parallel()
	s := ResourceFMEApiKey().Schema
	for _, attr := range []string{"api_key", "key_id"} {
		if !s[attr].Sensitive || !s[attr].Computed {
			t.Errorf("%s must be Computed and Sensitive", attr)
		}
	}
	for _, attr := range []string{"org_id", "project_id", "name", "api_key_type", "environment_id"} {
		if !s[attr].Required || !s[attr].ForceNew {
			t.Errorf("%s must be Required and ForceNew (v4 keys cannot be updated in place)", attr)
		}
	}
	if ResourceFMEApiKey().UpdateContext != nil {
		t.Error("harness_fme_api_key has no update path; v4 exposes only create, list and delete")
	}
}
