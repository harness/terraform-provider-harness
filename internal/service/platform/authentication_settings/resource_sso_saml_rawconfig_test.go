package authentication_settings_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

type ssoSAMLFakeServer struct {
	mu sync.Mutex

	configs map[string]*nextgen.SamlSettings
	nextID  int

	updateForms []map[string][]string
	enableReqs  map[string][]bool
}

func ssoSAMLFormString(values map[string][]string, key string) string {
	if v := values[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (f *ssoSAMLFakeServer) applyForm(config *nextgen.SamlSettings, values map[string][]string) {
	config.DisplayName = ssoSAMLFormString(values, "displayName")
	config.GroupMembershipAttr = ssoSAMLFormString(values, "groupMembershipAttr")
	config.AuthorizationEnabled = ssoSAMLFormString(values, "authorizationEnabled") == "true"
	config.LogoutUrl = ssoSAMLFormString(values, "logoutUrl")
	config.EntityIdentifier = ssoSAMLFormString(values, "entityIdentifier")
	config.SamlProviderType = ssoSAMLFormString(values, "samlProviderType")
	config.ClientId = ssoSAMLFormString(values, "clientId")
	config.FriendlySamlName = ssoSAMLFormString(values, "friendlySamlName")
	config.JitEnabled = ssoSAMLFormString(values, "jitEnabled") == "true"
	config.JitValidationKey = ssoSAMLFormString(values, "jitValidationKey")
	config.JitValidationValue = ssoSAMLFormString(values, "jitValidationValue")
}

func (f *ssoSAMLFakeServer) parseMultipart(r *http.Request) map[string][]string {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return nil
	}
	if file, _, err := r.FormFile("file"); err == nil {
		defer file.Close()
		_, _ = io.ReadAll(file)
	}
	return r.MultipartForm.Value
}

func (f *ssoSAMLFakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/ng/api/authentication-settings/v2":
		resp := nextgen.RestResponseAuthenticationSettingsV2Response{
			Resource: &nextgen.AuthenticationSettingsV2Response{},
		}
		for _, config := range f.configs {
			entry := *config
			resp.Resource.NgAuthSettings = append(resp.Resource.NgAuthSettings, entry)
		}
		_ = json.NewEncoder(w).Encode(resp)

	case r.Method == http.MethodPost && r.URL.Path == "/ng/api/authentication-settings/saml-metadata":
		values := f.parseMultipart(r)
		f.nextID++
		id := "saml-sso-" + strconv.Itoa(f.nextID)
		config := &nextgen.SamlSettings{SettingsType: "SAML", Identifier: id}
		f.applyForm(config, values)
		config.AuthenticationEnabled = false
		f.configs[id] = config
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseSamlSettingsDto{
			Resource: &nextgen.SamlSettingsDto{Uuid: id},
		})

	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata-upload/") && strings.HasSuffix(r.URL.Path, "/authentication"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata-upload/"), "/authentication")
		enable := r.URL.Query().Get("enable") == "true"
		if f.enableReqs == nil {
			f.enableReqs = map[string][]bool{}
		}
		f.enableReqs[id] = append(f.enableReqs[id], enable)
		if config, ok := f.configs[id]; ok {
			config.AuthenticationEnabled = enable
		}
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseBoolean{Resource: true})

	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata-upload/"):
		id := strings.TrimPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata-upload/")
		values := f.parseMultipart(r)
		f.updateForms = append(f.updateForms, values)
		if config, ok := f.configs[id]; ok {
			f.applyForm(config, values)
		}
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseSsoConfig{})

	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata/"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/ng/api/authentication-settings/saml-metadata/"), "/delete")
		delete(f.configs, id)
		_ = json.NewEncoder(w).Encode(nextgen.RestResponseSsoConfig{})

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func ssoSAMLTestConfig(endpoint, body string) string {
	return fmt.Sprintf(`
provider "harness" {
  endpoint         = %[1]q
  account_id       = "account-123"
  api_key          = "key"
  platform_api_key = "key"
}

resource "harness_platform_sso_saml" "test" {
%[2]s
}
`, endpoint, body)
}

func TestUnitSSOSAMLRawConfigPreservesStoredFields(t *testing.T) {
	fake := &ssoSAMLFakeServer{configs: map[string]*nextgen.SamlSettings{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	resourceName := "harness_platform_sso_saml.test"

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				// authentication_enabled and jit_enabled omitted on create: login
				// defaults to enabled (reconciled via the dedicated endpoint), JIT
				// defaults to disabled.
				Config: ssoSAMLTestConfig(server.URL, `  display_name          = "Corp SSO"
  metadata_xml          = "<xml>metadata</xml>"
  logout_url            = "https://logout.example.com"
  group_membership_attr = "groups"
  jit_enabled           = true
  jit_validation_key    = "key-1"
  jit_validation_value  = "value-1"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "authentication_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "jit_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "logout_url", "https://logout.example.com"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						for id, reqs := range fake.enableReqs {
							if len(reqs) != 1 || !reqs[0] {
								return fmt.Errorf("expected a single enable call for %s, got %v", id, reqs)
							}
							return nil
						}
						return fmt.Errorf("expected the enable endpoint to be called once")
					},
				),
			},
			{
				// display_name-only update with the optional fields dropped from the
				// config: the stored values are sent back, nothing is wiped and the
				// enable endpoint is not called again.
				Config: ssoSAMLTestConfig(server.URL, `  display_name = "Corp SSO Renamed"
  metadata_xml = "<xml>metadata</xml>"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "display_name", "Corp SSO Renamed"),
					resource.TestCheckResourceAttr(resourceName, "logout_url", "https://logout.example.com"),
					resource.TestCheckResourceAttr(resourceName, "group_membership_attr", "groups"),
					resource.TestCheckResourceAttr(resourceName, "jit_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "jit_validation_key", "key-1"),
					resource.TestCheckResourceAttr(resourceName, "jit_validation_value", "value-1"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.updateForms) != 1 {
							return fmt.Errorf("expected one update request, got %d", len(fake.updateForms))
						}
						form := fake.updateForms[0]
						if got := ssoSAMLFormString(form, "logoutUrl"); got != "https://logout.example.com" {
							return fmt.Errorf("expected stored logoutUrl sent, got %q", got)
						}
						if got := ssoSAMLFormString(form, "groupMembershipAttr"); got != "groups" {
							return fmt.Errorf("expected stored groupMembershipAttr sent, got %q", got)
						}
						if got := ssoSAMLFormString(form, "jitEnabled"); got != "true" {
							return fmt.Errorf("expected stored jitEnabled sent, got %q", got)
						}
						if got := ssoSAMLFormString(form, "jitValidationKey"); got != "key-1" {
							return fmt.Errorf("expected stored jitValidationKey sent, got %q", got)
						}
						for _, reqs := range fake.enableReqs {
							if len(reqs) != 1 {
								return fmt.Errorf("expected no further enable calls, got %v", reqs)
							}
						}
						return nil
					},
				),
			},
			{
				// Explicit toggle still goes through the dedicated endpoint.
				Config: ssoSAMLTestConfig(server.URL, `  display_name           = "Corp SSO Renamed"
  metadata_xml           = "<xml>metadata</xml>"
  authentication_enabled = false`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "authentication_enabled", "false"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						for _, reqs := range fake.enableReqs {
							if len(reqs) != 2 || reqs[1] {
								return fmt.Errorf("expected a second enable call with false, got %v", reqs)
							}
						}
						return nil
					},
				),
			},
		},
	})
}
