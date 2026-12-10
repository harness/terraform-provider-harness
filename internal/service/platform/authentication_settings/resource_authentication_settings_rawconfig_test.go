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

type rawConfigFakeServer struct {
	mu sync.Mutex

	twoFactor       bool
	domains         []string
	publicAccess    bool
	sessionTimeout  int32
	absoluteTimeout int32

	twoFactorReqs    []nextgen.TwoFactorAdminOverrideSettings
	domainReqs       [][]string
	sessionReqs      []nextgen.SessionTimeoutSettings
	publicAccessReqs []bool
}

func (f *rawConfigFakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/ng/api/authentication-settings/v2":
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseAuthenticationSettingsV2Response{
			Resource: &nextgen.AuthenticationSettingsV2Response{
				TwoFactorEnabled:                f.twoFactor,
				WhitelistedDomains:              f.domains,
				AuthenticationMechanism:         "USER_PASSWORD",
				SessionTimeoutInMinutes:         f.sessionTimeout,
				AbsoluteSessionTimeoutInMinutes: f.absoluteTimeout,
				PublicAccessEnabled:             f.publicAccess,
			},
		})
	case r.Method == http.MethodPut && r.URL.Path == "/ng/api/authentication-settings/two-factor-admin-override-settings":
		var body nextgen.TwoFactorAdminOverrideSettings
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.twoFactorReqs = append(f.twoFactorReqs, body)
		f.twoFactor = body.AdminOverrideTwoFactorEnabled
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: f.twoFactor})
	case r.Method == http.MethodPut && r.URL.Path == "/ng/api/authentication-settings/whitelisted-domains":
		var body []string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.domainReqs = append(f.domainReqs, body)
		f.domains = body
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})
	case r.Method == http.MethodPut && r.URL.Path == "/ng/api/authentication-settings/session-timeout-account-level":
		var body nextgen.SessionTimeoutSettings
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.sessionReqs = append(f.sessionReqs, body)
		f.sessionTimeout = body.SessionTimeOutInMinutes
		f.absoluteTimeout = body.AbsoluteSessionTimeOutInMinutes
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})
	case r.Method == http.MethodPut && r.URL.Path == "/ng/api/authentication-settings/public-access":
		var body bool
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.publicAccessReqs = append(f.publicAccessReqs, body)
		f.publicAccess = body
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func rawConfigTestConfig(endpoint string, sessionTimeout int) string {
	return fmt.Sprintf(`
provider "harness" {
  endpoint         = %[1]q
  account_id       = "account-123"
  api_key          = "key"
  platform_api_key = "key"
}

resource "harness_platform_authentication_settings" "test" {
  two_factor_enabled      = true
  session_timeout_minutes = %[2]d
  whitelisted_domains     = []
  public_access_enabled   = false
}
`, endpoint, sessionTimeout)
}

func TestUnitAuthSettingsRawConfigFlows(t *testing.T) {
	fake := &rawConfigFakeServer{
		domains:         []string{"seed.example.com"},
		publicAccess:    true,
		sessionTimeout:  45,
		absoluteTimeout: 240,
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	resourceName := "harness_platform_authentication_settings.test"

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: rawConfigTestConfig(server.URL, 60),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "two_factor_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "session_timeout_minutes", "60"),
					resource.TestCheckResourceAttr(resourceName, "absolute_session_timeout_minutes", "240"),
					resource.TestCheckResourceAttr(resourceName, "whitelisted_domains.#", "0"),
					resource.TestCheckResourceAttr(resourceName, "public_access_enabled", "false"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.twoFactorReqs) != 1 || !fake.twoFactorReqs[0].AdminOverrideTwoFactorEnabled {
							return fmt.Errorf("expected one two-factor enable request, got %+v", fake.twoFactorReqs)
						}
						if len(fake.sessionReqs) != 1 || fake.sessionReqs[0].SessionTimeOutInMinutes != 60 || fake.sessionReqs[0].AbsoluteSessionTimeOutInMinutes != 240 {
							return fmt.Errorf("expected session request {60, 240}, got %+v", fake.sessionReqs)
						}
						if len(fake.domainReqs) != 1 || len(fake.domainReqs[0]) != 0 {
							return fmt.Errorf("expected one empty whitelisted-domains request, got %+v", fake.domainReqs)
						}
						if len(fake.publicAccessReqs) != 1 || fake.publicAccessReqs[0] {
							return fmt.Errorf("expected one public-access=false request, got %+v", fake.publicAccessReqs)
						}
						return nil
					},
				),
			},
			{
				Config: rawConfigTestConfig(server.URL, 90),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "session_timeout_minutes", "90"),
					resource.TestCheckResourceAttr(resourceName, "absolute_session_timeout_minutes", "240"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.twoFactorReqs) != 1 {
							return fmt.Errorf("expected no additional two-factor request on unrelated update, got %d", len(fake.twoFactorReqs))
						}
						if len(fake.sessionReqs) != 2 || fake.sessionReqs[1].SessionTimeOutInMinutes != 90 || fake.sessionReqs[1].AbsoluteSessionTimeOutInMinutes != 240 {
							return fmt.Errorf("expected second session request {90, 240}, got %+v", fake.sessionReqs)
						}
						if len(fake.domainReqs) != 1 {
							return fmt.Errorf("expected no additional whitelisted-domains request, got %d", len(fake.domainReqs))
						}
						if len(fake.publicAccessReqs) != 1 {
							return fmt.Errorf("expected no additional public-access request, got %d", len(fake.publicAccessReqs))
						}
						return nil
					},
				),
			},
		},
	})
}
