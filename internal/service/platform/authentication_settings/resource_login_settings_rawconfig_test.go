package authentication_settings_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

type loginSettingsFakeServer struct {
	mu sync.Mutex

	settings nextgen.LoginSettings

	updateReqs []nextgen.LoginSettings
}

func (f *loginSettingsFakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/ng/api/authentication-settings/v2":
		settings := f.settings
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseAuthenticationSettingsV2Response{
			Resource: &nextgen.AuthenticationSettingsV2Response{
				NgAuthSettings: []nextgen.SamlSettings{
					{SettingsType: "USER_PASSWORD", LoginSettings: &settings},
				},
			},
		})
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/ng/api/authentication-settings/login-settings/"):
		var body nextgen.LoginSettings
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.updateReqs = append(f.updateReqs, body)
		f.settings = body
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseLoginSettings{Resource: &body})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func loginSettingsTestConfig(endpoint, strengthBlock string) string {
	return fmt.Sprintf(`
provider "harness" {
  endpoint         = %[1]q
  account_id       = "account-123"
  api_key          = "key"
  platform_api_key = "key"
}

resource "harness_platform_login_settings" "test" {
%[2]s
}
`, endpoint, strengthBlock)
}

func TestUnitLoginSettingsPasswordStrengthValidation(t *testing.T) {
	fake := &loginSettingsFakeServer{settings: nextgen.LoginSettings{
		Uuid:                     "ls-uuid-1",
		AccountId:                "account-123",
		PasswordStrengthPolicy:   &nextgen.PasswordStrengthPolicy{Enabled: false},
		UserLockoutPolicy:        &nextgen.UserLockoutPolicy{EnableLockoutPolicy: false, NumberOfFailedAttemptsBeforeLockout: 5, LockOutPeriod: 24, NotifyUser: true},
		PasswordExpirationPolicy: &nextgen.PasswordExpirationPolicy{Enabled: false, DaysBeforePasswordExpires: 90, DaysBeforeUserNotifiedOfPasswordExpiration: 5},
	}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	resourceName := "harness_platform_login_settings.test"

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: loginSettingsTestConfig(server.URL, `  password_strength_policy {
    enabled = true
  }`),
				ExpectError: regexp.MustCompile("min_number_of_characters must be greater than 0"),
			},
			{
				Config: loginSettingsTestConfig(server.URL, `  password_strength_policy {
    enabled                = true
    min_number_of_characters = 12
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "password_strength_policy.0.enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "password_strength_policy.0.min_number_of_characters", "12"),
					resource.TestCheckResourceAttr(resourceName, "password_strength_policy.0.min_number_of_uppercase_characters", "0"),
					resource.TestCheckResourceAttr(resourceName, "password_strength_policy.0.min_number_of_digits", "0"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.updateReqs) != 1 {
							return fmt.Errorf("expected one update request, got %d", len(fake.updateReqs))
						}
						policy := fake.updateReqs[0].PasswordStrengthPolicy
						if policy == nil || !policy.Enabled || policy.MinNumberOfCharacters != 12 {
							return fmt.Errorf("unexpected strength policy sent: %+v", policy)
						}
						if policy.MinNumberOfUppercaseCharacters != 0 || policy.MinNumberOfLowercaseCharacters != 0 || policy.MinNumberOfSpecialCharacters != 0 || policy.MinNumberOfDigits != 0 {
							return fmt.Errorf("expected omitted minimums sent as 0 (rule disabled), got %+v", policy)
						}
						return nil
					},
				),
			},
		},
	})
}
