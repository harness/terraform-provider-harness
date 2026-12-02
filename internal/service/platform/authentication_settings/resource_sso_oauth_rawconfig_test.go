package authentication_settings_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

type ssoOAuthFakeServer struct {
	mu sync.Mutex

	mechanism string
	providers []string
	filter    string
	hasOAuth  bool

	updateProviderReqs []nextgen.OAuthSettings
}

func (f *ssoOAuthFakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/ng/api/authentication-settings/v2":
		resp := nextgen.RestResponseAuthenticationSettingsV2Response{
			Resource: &nextgen.AuthenticationSettingsV2Response{
				AuthenticationMechanism: f.mechanism,
			},
		}
		if f.hasOAuth {
			resp.Resource.NgAuthSettings = []nextgen.SamlSettings{
				{SettingsType: "OAUTH", AllowedProviders: f.providers, Filter: f.filter},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	case r.Method == http.MethodPut && r.URL.Path == "/ng/api/authentication-settings/oauth/update-providers":
		var body nextgen.OAuthSettings
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.updateProviderReqs = append(f.updateProviderReqs, body)
		f.providers = body.AllowedProviders
		f.filter = body.Filter
		f.hasOAuth = true
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})
	case r.Method == http.MethodDelete && r.URL.Path == "/ng/api/authentication-settings/oauth/remove-mechanism":
		f.hasOAuth = false
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func ssoOAuthTestConfig(endpoint, filterLine string) string {
	return fmt.Sprintf(`
provider "harness" {
  endpoint         = %[1]q
  account_id       = "account-123"
  api_key          = "key"
  platform_api_key = "key"
}

resource "harness_platform_sso_oauth" "test" {
  allowed_providers = ["GITHUB", "GOOGLE"]
%[2]s
}
`, endpoint, filterLine)
}

func TestUnitSSOOAuthRawConfigFilterCarryOver(t *testing.T) {
	fake := &ssoOAuthFakeServer{
		mechanism: "USER_PASSWORD",
		hasOAuth:  true,
		providers: []string{"GITHUB"},
		filter:    "corp",
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	resourceName := "harness_platform_sso_oauth.test"

	lastSentFilter := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.updateProviderReqs) == 0 {
				return fmt.Errorf("expected at least one update request")
			}
			got := fake.updateProviderReqs[len(fake.updateProviderReqs)-1].Filter
			if got != want {
				return fmt.Errorf("expected filter %q in last update request, got %q", want, got)
			}
			return nil
		}
	}

	updateReqCount := func(want int) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.updateProviderReqs) != want {
				return fmt.Errorf("expected %d update requests, got %d", want, len(fake.updateProviderReqs))
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: ssoOAuthTestConfig(server.URL, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "filter", "corp"),
					lastSentFilter("corp"),
				),
			},
			{
				Config: ssoOAuthTestConfig(server.URL, `  filter = "team"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "filter", "team"),
					lastSentFilter("team"),
				),
			},
			{
				Config: ssoOAuthTestConfig(server.URL, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "filter", "team"),
					updateReqCount(2),
				),
			},
		},
	})
}
