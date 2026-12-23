/*
Run provider strategy validation and environment precedence checks without credentials.

	go test ./internal/provider -run '^TestUnitProviderImportStrategy$' -count=1 -v
*/
package provider

import (
	"context"
	"testing"

	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestUnitProviderImportStrategy(t *testing.T) {
	for _, tc := range []struct{ name, env, setting, want string }{
		{"disabled", "", "", ""},
		{"environment", "auto_import_if_exists", "", "auto_import_if_exists"},
		{"override", "auto_import_if_exists", "diff_if_exists", "diff_if_exists"},
		{"invalid", "invalid", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HARNESS_IMPORT_STRATEGY", tc.env)
			p := Provider("test")()
			cfg := map[string]interface{}{"endpoint": "https://example.com/gateway", "platform_api_key": "test", "account_id": "account"}
			if tc.setting != "" {
				cfg["import_strategy"] = tc.setting
			}
			diags := p.Configure(context.Background(), terraform.NewResourceConfigRaw(cfg))
			if tc.name == "invalid" {
				require.True(t, diags.HasError())
				require.Contains(t, diags[0].Summary, "import_strategy")
				return
			}
			require.False(t, diags.HasError(), "%v", diags)
			require.Equal(t, tc.want, p.Meta().(*internal.Session).ImportStrategy)
		})
	}
}
