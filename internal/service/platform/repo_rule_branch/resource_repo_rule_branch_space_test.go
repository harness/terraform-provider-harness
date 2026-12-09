package repo_rule_branch_test

import (
	"fmt"
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/harness/terraform-provider-harness/internal/service/platform/repo_rule_branch"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/stretchr/testify/require"
)

func TestSpaceRepoRuleSchema(t *testing.T) {
	ruleResource := repo_rule_branch.ResourceRepoBranchRule()
	require.True(t, ruleResource.Schema["repo_identifier"].ForceNew)
	require.Equal(t, []string{"repo_identifier"}, ruleResource.Schema["repo_target"].ConflictsWith)
}

func TestFakeSpaceRepoRuleLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		org      string
		project  string
		importID string
	}{
		{name: "project", org: "org", project: "proj", importID: "org/proj//space_rule"},
		{name: "org", org: "org", importID: "org//space_rule"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := acctest.NewFakeCodeAPI(t)
			fake.SetProviderEnv(t)

			resource.UnitTest(t, resource.TestCase{
				ProviderFactories: acctest.ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testSpaceRepoRuleConfig(tc.org, tc.project, description, "service-*", true),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(resourceName, "identifier", "space_rule"),
							resource.TestCheckResourceAttr(resourceName, "repo_identifier", ""),
							resource.TestCheckResourceAttr(resourceName, "repo_target.0.include.0.ids.0", "101"),
							resource.TestCheckResourceAttr(resourceName, "repo_target.0.include.0.patterns.0", "service-*"),
							resource.TestCheckResourceAttr(resourceName, "repo_target.0.exclude.0.ids.0", "103"),
							resource.TestCheckResourceAttr("data."+resourceName, "repo_target.0.include.0.patterns.0", "service-*"),
						),
					},
					{
						Config:   testSpaceRepoRuleConfig(tc.org, tc.project, description, "service-*", true),
						PlanOnly: true,
					},
					{
						Config: testSpaceRepoRuleConfig(tc.org, tc.project, updatedDescription, "payments-*", true),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(resourceName, "description", updatedDescription),
							resource.TestCheckResourceAttr(resourceName, "repo_target.0.include.0.patterns.0", "payments-*"),
							resource.TestCheckResourceAttr("data."+resourceName, "repo_target.0.include.0.patterns.0", "payments-*"),
						),
					},
					{
						Config: testSpaceRepoRuleConfig(tc.org, tc.project, updatedDescription, "", true),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(resourceName, "repo_target.#", "0"),
							resource.TestCheckResourceAttr("data."+resourceName, "repo_target.#", "0"),
						),
					},
					{
						ResourceName:      resourceName,
						ImportState:       true,
						ImportStateId:     tc.importID,
						ImportStateVerify: true,
					},
				},
			})

			scopes := fake.RequestScopes()
			require.NotEmpty(t, scopes)
			for _, scope := range scopes {
				require.Equal(t, tc.org, scope.OrgIdentifier)
				require.Equal(t, tc.project, scope.ProjectIdentifier)
			}

			if fake.Has("rules/space_rule") {
				t.Fatal("space rule still exists in the fake after destroy")
			}
		})
	}
}

func TestFakeSpaceRepoRuleWithoutTarget(t *testing.T) {
	fake := acctest.NewFakeCodeAPI(t)
	fake.SetProviderEnv(t)

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testSpaceRepoRuleConfig("org", "", description, "", false),
				Check:  resource.TestCheckResourceAttr(resourceName, "repo_target.#", "0"),
			},
			{
				Config:   testSpaceRepoRuleConfig("org", "", description, "", false),
				PlanOnly: true,
			},
		},
	})
}

func testSpaceRepoRuleConfig(org, project, description, includePattern string, withDataSource bool) string {
	scope := fmt.Sprintf("org_id = %q", org)
	if project != "" {
		scope += fmt.Sprintf("\nproject_id = %q", project)
	}

	dataSource := ""
	if withDataSource {
		dataSource = fmt.Sprintf(`
		data "harness_platform_repo_rule_branch" "test" {
			identifier = harness_platform_repo_rule_branch.test.identifier
			%[1]s
			state = "active"
			bypass {}
			policies {}
		}
		`, scope)
	}

	repoTarget := ""
	if includePattern != "" {
		repoTarget = fmt.Sprintf(`
			repo_target {
				include {
					ids = [101, 102]
					patterns = [%q]
				}
				exclude {
					ids = [103]
					patterns = ["*-sandbox"]
				}
			}
		`, includePattern)
	}

	return fmt.Sprintf(`
		resource "harness_platform_repo_rule_branch" "test" {
			identifier = "space_rule"
			%[1]s
			description = %[2]q
			state = "active"
			pattern {
				default_branch = true
			}
			policies {
				require_pull_request = true
				allow_merge_strategies = ["merge"]
			}
			bypass {}
			%[3]s
		}
		%[4]s
	`, scope, description, repoTarget, dataSource)
}
