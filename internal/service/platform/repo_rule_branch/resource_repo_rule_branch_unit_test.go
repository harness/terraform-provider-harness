package repo_rule_branch

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

func TestRepoTargetFiltersEmpty(t *testing.T) {
	require.Nil(t, buildRepoTargetFilter(nil))
	require.Nil(t, readRepoTargetFilter(nil))
	require.Nil(t, readRepoTargetFilter(&code.ProtectionRepoTargetFilter{}))

	d := schema.TestResourceDataRaw(t, map[string]*schema.Schema{
		"repo_target": createSchema()["repo_target"],
	}, nil)
	readRepoTarget(d, &code.ProtectionRepoTarget{
		Include: &code.ProtectionRepoTargetFilter{},
		Exclude: &code.ProtectionRepoTargetFilter{},
	})
	require.Empty(t, d.Get("repo_target").(*schema.Set).List())
}

func TestRepoTargetIDValidation(t *testing.T) {
	idsSchema := repoTargetFilterSchema("").Elem.(*schema.Resource).Schema["ids"].Elem.(*schema.Schema)
	for _, tc := range []struct {
		value int
		valid bool
	}{
		{value: math.MinInt32, valid: true},
		{value: 0, valid: true},
		{value: math.MaxInt32, valid: true},
		{value: math.MinInt32 - 1, valid: false},
		{value: math.MaxInt32 + 1, valid: false},
	} {
		_, errs := idsSchema.ValidateFunc(tc.value, "ids")
		if tc.valid {
			require.Empty(t, errs)
		} else {
			require.NotEmpty(t, errs)
		}
	}
}

func TestRepoRuleNotFound(t *testing.T) {
	for _, tc := range []struct {
		name           string
		repoIdentifier string
		path           string
	}{
		{name: "space", path: "/rules/missing"},
		{name: "repository", repoIdentifier: "repo", path: "/repos/repo/rules/missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, tc.path, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"missing"}`))
			}))
			t.Cleanup(server.Close)

			cfg := code.NewConfiguration()
			cfg.BasePath = server.URL
			cfg.AccountId = "account"
			meta := &internal.Session{AccountId: cfg.AccountId, CodeClient: code.NewAPIClient(cfg)}

			resourceData := ResourceRepoBranchRule().TestResourceData()
			resourceData.SetId("missing")
			require.NoError(t, resourceData.Set("repo_identifier", tc.repoIdentifier))
			resourceDiagnostics := resourceRepoBranchRuleRead(context.Background(), resourceData, meta)
			require.False(t, resourceDiagnostics.HasError(), resourceDiagnostics)
			require.Empty(t, resourceData.Id())

			dataSourceData := DataSourceRepoBranchRule().TestResourceData()
			require.NoError(t, dataSourceData.Set("identifier", "missing"))
			require.NoError(t, dataSourceData.Set("repo_identifier", tc.repoIdentifier))
			dataSourceDiagnostics := dataSourceRepoRuleRead(context.Background(), dataSourceData, meta)
			require.False(t, dataSourceDiagnostics.HasError(), dataSourceDiagnostics)
			require.Empty(t, dataSourceData.Id())

			resourceData.SetId("missing")
			deleteDiagnostics := resourceRepoBranchRuleDelete(context.Background(), resourceData, meta)
			require.False(t, deleteDiagnostics.HasError(), deleteDiagnostics)
		})
	}
}
