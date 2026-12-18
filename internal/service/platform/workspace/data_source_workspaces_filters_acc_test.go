/*
IaCM Workspace Filters — Terraform Acceptance Tests (TestAccDataSourceWorkspacesFilters*)

# Required environment variables

    export TF_ACC=1
    export HARNESS_ACCOUNT_ID='<account-id>'
    export HARNESS_PLATFORM_API_KEY='<pat-or-sa-key>'
    export HARNESS_IACM_TEST_ORG_ID='<org-id>'
    export HARNESS_IACM_TEST_PROJECT_ID='<project-id>'

    # Optional per-run JSONL resource journal
    export HARNESS_IACM_TEST_LOG_PATH=/tmp/hsf177-tf

    # Check the Bash environment without printing credentials.
    for v in TF_ACC HARNESS_ACCOUNT_ID HARNESS_PLATFORM_API_KEY HARNESS_IACM_TEST_ORG_ID HARNESS_IACM_TEST_PROJECT_ID; do
      if [ -n "${!v}" ]; then echo "$v=(set)"; else echo "$v=(MISSING)"; fi
    done

# Run from the terraform-provider-harness root

    # All 27 filter tests
    go test -v -run '^TestAccDataSourceWorkspacesFilters' \
      -count=1 -timeout=55m ./internal/service/platform/workspace


# Shared setup and cleanup

These tests make live Harness API calls in the existing organization and project.
Use a dedicated test project and a least-privilege platform key. The SDK creates
a Harness Code repository, commits main.tf and creates four workspaces. Terraform
reads harness_platform_workspaces for every selected case. The SDK registers
cleanup for the resources it creates. For interrupted runs, check the journal
and the hsf177tf prefix in the test log.

# Phases

    Initial        All four inactive. Tag and search tests stop here.
    After drift    Store the key in a temporary project secret. Apply a and b,
                   change b's marker variable outside Terraform and detect drift.
    Recovery       Re-apply b and verify that its marker returns to original.
    Configuration  Change c's Terraform version from 1.5.6 to 1.5.7.

Only selected phases and their prerequisites run. Configuration alone needs
no pipeline or secret. The pipeline stages run in Harness Cloud and consume
IaCM execution time. The API key stays out of main.tf and the resource journal.

# Workspace fixtures

Both the name and identifier start with the same random prefix. The letters
in expected results below refer to the final character of each identifier.

    ID suffix   Name suffix         Tags
    -node-a     -ServiceA API       env:prod, team:platform
    -node-b     -ServiceA Worker    env:dev, team:sre
    -node-c     -ServiceB API       env:prod, region:east
    -node-d     -ServiceB Worker    (none)

# Reading the test cases

Every search_term starts with the run prefix to exclude other workspaces in
the project. Search cases append a suffix to target a name or identifier.
Tags and statuses each match any listed value. All supplied filter groups
must match. The tests check both identifiers and workspaces in Terraform state.

# Tag tests

    TagsIncludeUntaggedWorkspace              No tag or status filters -> a, b, c, d
    TagsMatchBareKey                          team -> a, b
    TagsMatchAnyBareKey                       team OR region -> a, b, c
    TagsMatchExactValue                       env:prod -> a, c
    TagsMatchMultipleValuesForSameKey         env:prod OR env:dev -> a, b, c
    TagsCombineBareKeyAndValue                team OR env:prod -> a, b, c
    TagsMissingKeyReturnsNoMatches            missing -> no matches
    TagsMatchValuesCaseSensitively            env:PROD -> no matches
    TagsDuplicateFiltersReturnOneWorkspace    team:sre twice -> b once

# Status and configuration tests

    StatusInactiveBeforeApply                 inactive -> a, b, c, d
    StatusActiveReturnsNoMatches              active before apply -> no matches
    StatusActive                              active after drift -> a
    StatusInactive                            inactive after drift -> c, d
    StatusDrifted                             drifted -> b
    StatusMatchAnyStatus                      active OR drifted -> a, b
    StatusCombinedWithTags                    (region OR team:sre) AND (active OR drifted) -> b
    StatusDisjointTagsReturnNoMatches         env:prod AND drifted -> no matches
    StatusDriftRecovery                       active after re-apply -> a, b
    ConfigurationApplyNeeded                  apply_needed -> c

# Search tests

    SearchPartialName                         -sErViCeA -> a, b
    SearchPartialIdentifier                   -NoDe-C -> c
    SearchNameWithTags                        -servicea AND env:prod -> a
    SearchIdentifierWithStatus                -node-b AND inactive -> b
    SearchNameWithTagsAndStatus               -servicea AND env:prod AND inactive -> a
    SearchIdentifierWithTagsAndStatus         -node-c AND region AND inactive -> c
    SearchExcludedByTags                      -node-b AND env:prod AND inactive -> no matches
    SearchExcludedByStatus                    -servicea AND env:prod AND active -> no matches
*/

package workspace_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

// List the workspaces created for this run using only the shared prefix.
// Expect all four workspaces, including d, which has no tags.
func TestAccDataSourceWorkspacesFiltersTagsIncludeUntaggedWorkspace(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{}, "a", "b", "c", "d")
}

// Search for the team key without specifying a value.
// Expect a (platform) and b (sre), the two workspaces with a team tag.
func TestAccDataSourceWorkspacesFiltersTagsMatchBareKey(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["team"]`}, "a", "b")
}

// Match either the team key or the region key.
// Expect a and b through team and c through region.
func TestAccDataSourceWorkspacesFiltersTagsMatchAnyBareKey(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["team", "region"]`}, "a", "b", "c")
}

// Match the exact env:prod tag.
// Expect a and c. Workspace b has env:dev and d has no env tag.
func TestAccDataSourceWorkspacesFiltersTagsMatchExactValue(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["env:prod"]`}, "a", "c")
}

// Supply two alternative values for the env key.
// Expect a and c for prod and b for dev.
func TestAccDataSourceWorkspacesFiltersTagsMatchMultipleValuesForSameKey(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["env:prod", "env:dev"]`}, "a", "b", "c")
}

// Combine a bare team key with the exact env:prod tag.
// Expect a, b and c. Workspace a matches both filters and must appear only once.
func TestAccDataSourceWorkspacesFiltersTagsCombineBareKeyAndValue(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["team", "env:prod"]`}, "a", "b", "c")
}

// Search for a tag key absent from every fixture.
// Expect empty identifiers and workspaces lists without a read error.
func TestAccDataSourceWorkspacesFiltersTagsMissingKeyReturnsNoMatches(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["missing"]`})
}

// Search for uppercase PROD when a and c carry lowercase prod.
// Expect no matches because tag values are case-sensitive.
func TestAccDataSourceWorkspacesFiltersTagsMatchValuesCaseSensitively(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["env:PROD"]`})
}

// Repeat the same team:sre filter.
// Expect b exactly once in both output lists.
func TestAccDataSourceWorkspacesFiltersTagsDuplicateFiltersReturnOneWorkspace(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `tags = ["team:sre", "team:sre"]`}, "b")
}

// Select inactive workspaces before any IaCM pipeline has run.
// Expect all four fixtures and verify each returned status is inactive.
func TestAccDataSourceWorkspacesFiltersStatusInactiveBeforeApply(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `status = ["inactive"]`}, "a", "b", "c", "d")
}

// Request active workspaces from a run containing only inactive fixtures.
// Expect both output lists to be empty.
func TestAccDataSourceWorkspacesFiltersStatusActiveReturnsNoMatches(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{filters: `status = ["active"]`})
}

// After b drifts, a is the only applied workspace still active.
func TestAccDataSourceWorkspacesFiltersStatusActive(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `status = ["active"]`}, "a")
}

// Only c and d have never been applied.
func TestAccDataSourceWorkspacesFiltersStatusInactive(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `status = ["inactive"]`}, "c", "d")
}

// Change b's marker outside Terraform and detect drift. Expect b alone.
func TestAccDataSourceWorkspacesFiltersStatusDrifted(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `status = ["drifted"]`}, "b")
}

// The status list must include both active a and drifted b.
func TestAccDataSourceWorkspacesFiltersStatusMatchAnyStatus(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `status = ["drifted","active"]`}, "a", "b")
}

// Workspace a lacks both tags and c is inactive. Only b matches both groups.
func TestAccDataSourceWorkspacesFiltersStatusCombinedWithTags(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `tags = ["region", "team:sre"]
  status = ["active", "drifted"]`}, "b")
}

// Neither production workspace has drifted. Workspace b has env:dev.
func TestAccDataSourceWorkspacesFiltersStatusDisjointTagsReturnNoMatches(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterDrift, filters: `tags = ["env:prod"]
  status = ["drifted"]`})
}

// Re-apply b to restore its variable. Terraform should now list both a and b as active.
func TestAccDataSourceWorkspacesFiltersStatusDriftRecovery(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterRecovery, filters: `status = ["active"]`}, "a", "b")
}

// Update c's provisioner version without applying it. Only c should need an apply.
func TestAccDataSourceWorkspacesFiltersConfigurationApplyNeeded(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{phase: afterVersionChange, filters: `status = ["apply_needed"]`}, "c")
}

// Search for ServiceA using mixed case and omit the API or Worker suffix.
// Expect a and b through their names. Neither identifier contains ServiceA.
func TestAccDataSourceWorkspacesFiltersSearchPartialName(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{searchSuffix: "-sErViCeA"}, "a", "b")
}

// Append a mixed-case identifier suffix to the search prefix.
// Expect only c through its identifier. Its name ends in ServiceB API.
func TestAccDataSourceWorkspacesFiltersSearchPartialIdentifier(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{searchSuffix: "-NoDe-C"}, "c")
}

// Restrict the ServiceA name matches to production workspaces.
// Expect a. The tag excludes b and the name excludes c.
func TestAccDataSourceWorkspacesFiltersSearchNameWithTags(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{searchSuffix: "-servicea", filters: `tags = ["env:prod"]`}, "a")
}

// Search for the identifier of b and require inactive status.
// Expect b alone even though all four workspaces are inactive.
func TestAccDataSourceWorkspacesFiltersSearchIdentifierWithStatus(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{searchSuffix: "-node-b", filters: `status = ["inactive"]`}, "b")
}

// Combine a ServiceA name search with env:prod and inactive status.
// Expect only a to satisfy all three filters.
func TestAccDataSourceWorkspacesFiltersSearchNameWithTagsAndStatus(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{
		searchSuffix: "-servicea",
		filters: `tags = ["env:prod"]
  status = ["inactive"]`,
	}, "a")
}

// Combine an identifier search with the bare region key and inactive status.
// Expect c, which has region:east and is inactive.
func TestAccDataSourceWorkspacesFiltersSearchIdentifierWithTagsAndStatus(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{
		searchSuffix: "-node-c",
		filters: `tags = ["region"]
  status = ["inactive"]`,
	}, "c")
}

// Search for inactive workspace b and require env:prod.
// Expect no matches because b has env:dev.
func TestAccDataSourceWorkspacesFiltersSearchExcludedByTags(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{
		searchSuffix: "-node-b",
		filters: `tags = ["env:prod"]
  status = ["inactive"]`,
	})
}

// Require active status for a production workspace whose name contains ServiceA.
// Expect no matches because a satisfies the name and tag filters but is inactive.
func TestAccDataSourceWorkspacesFiltersSearchExcludedByStatus(t *testing.T) {
	checkWorkspaceFilters(t, workspaceFilterCase{
		searchSuffix: "-servicea",
		filters: `tags = ["env:prod"]
  status = ["active"]`,
	})
}

// workspaceFilterCase holds one data source query and its expected workspace ID suffixes.
type workspaceFilterCase struct {
	searchSuffix, filters string
	phase                 workspaceFilterPhase
	name                  string
	matches               []string
	err                   error
}

type workspaceFilterRun struct {
	once  sync.Once
	cases []*workspaceFilterCase
}

var selectedWorkspaceFilters *workspaceFilterRun

// Top-level tests register serially before t.Parallel releases them.
// Share a fixture across selected tests, even with -parallel=1. Each test
// reports its own result after the shared Terraform checks finish.
func checkWorkspaceFilters(t *testing.T, tc workspaceFilterCase, matches ...string) {
	t.Helper()
	if testing.Short() || os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run live IaCM workspace filter tests")
	}
	if selectedWorkspaceFilters == nil {
		selectedWorkspaceFilters = &workspaceFilterRun{}
	}
	run := selectedWorkspaceFilters
	tc.name = strings.TrimPrefix(t.Name(), "TestAccDataSourceWorkspacesFilters")
	tc.matches = matches
	tc.err = fmt.Errorf("shared workspace fixture did not complete")
	run.cases = append(run.cases, &tc)
	t.Parallel()
	run.once.Do(func() {
		selectedWorkspaceFilters = nil // A new -count iteration gets a fresh fixture.
		run.execute(t)
	})
	require.NoError(t, tc.err)
}

type workspaceFilterPhase int

const (
	initialWorkspaces workspaceFilterPhase = iota
	afterDrift
	afterRecovery
	afterVersionChange
)

// Initialize the Terraform test harness before creating any live resources.
func (run *workspaceFilterRun) execute(t *testing.T) {
	t.Helper()
	scope, err := filterScopeFromEnv()
	require.NoError(t, err)
	key := os.Getenv("HARNESS_PLATFORM_API_KEY")
	if strings.TrimSpace(key) == "" {
		t.Fatal("HARNESS_PLATFORM_API_KEY is required")
	}
	if endpoint := strings.TrimRight(os.Getenv("HARNESS_ENDPOINT"), "/"); endpoint != "" && endpoint != utils.BaseUrl {
		t.Fatal("HARNESS_ENDPOINT must match the SDK fixture endpoint " + utils.BaseUrl)
	}
	prefix := "hsf177tf" + strings.ToLower(rand.Text()[:10])
	test := acctest.GetNewResourceTestCase(t)
	var resources *workspaceFilterResources
	test.Steps = run.steps(scope, prefix, func(phase workspaceFilterPhase) {
		if resources == nil {
			resources = setupWorkspaceResources(t, scope, prefix, key)
		}
		switch phase {
		case afterDrift:
			resources.setupWorkspaceStatuses(t, key)
		case afterRecovery:
			resources.recoverDrift(t)
		case afterVersionChange:
			resources.changeTerraformVersion(t)
		}
	}, func(tc *workspaceFilterCase, state *terraform.State) {
		tc.err = tc.check(resources)(state)
		if tc.err != nil {
			resources.checkFailed = true
		}
	})
	resource.Test(t, test)
}

// Each step contains only Terraform data sources for that phase. Run the
// drift prerequisite even when recovery is the only selected test.
func (run *workspaceFilterRun) steps(scope filterScope, prefix string, prepare func(workspaceFilterPhase), check func(*workspaceFilterCase, *terraform.State)) []resource.TestStep {
	groups := map[workspaceFilterPhase][]*workspaceFilterCase{}
	for _, tc := range run.cases {
		groups[tc.phase] = append(groups[tc.phase], tc)
	}
	var steps []resource.TestStep
	for _, phase := range []workspaceFilterPhase{initialWorkspaces, afterDrift, afterRecovery, afterVersionChange} {
		cases := groups[phase]
		if len(cases) == 0 {
			continue
		}
		var config strings.Builder
		for _, tc := range cases {
			fmt.Fprintf(&config, `
data "harness_platform_workspaces" %q {
  org_id      = %q
  project_id  = %q
  search_term = %q
  %s
}
`, tc.name, scope.org, scope.project, prefix+tc.searchSuffix, tc.filters)
		}
		steps = append(steps, resource.TestStep{
			Config: config.String(),
			PreConfig: func() {
				if phase == afterRecovery && len(groups[afterDrift]) == 0 {
					prepare(afterDrift)
				}
				prepare(phase)
			},
			Check: func(state *terraform.State) error {
				for _, tc := range cases {
					check(tc, state)
				}
				return nil
			},
		})
	}
	return steps
}

func (phase workspaceFilterPhase) status(suffix string) string {
	switch phase {
	case afterDrift:
		if suffix == "a" {
			return "active"
		}
		if suffix == "b" {
			return "drifted"
		}
	case afterRecovery:
		if suffix == "a" || suffix == "b" {
			return "active"
		}
	case afterVersionChange:
		if suffix == "c" {
			return "apply_needed"
		}
	}
	return "inactive"
}

// Compare exact membership in both Terraform outputs without relying on API
// order. Match each workspace's status and tags against the same identifier.
func (tc workspaceFilterCase) check(f *workspaceFilterResources) resource.TestCheckFunc {
	name := "data.harness_platform_workspaces." + tc.name
	count := strconv.Itoa(len(tc.matches))
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(name, "identifiers.#", count),
		resource.TestCheckResourceAttr(name, "workspaces.#", count),
	}
	for _, suffix := range tc.matches {
		id := f.workspaceID(suffix)
		attrs := map[string]string{"identifier": id, "status": tc.phase.status(suffix), "name": f.workspaceName(id), "tags.%": strconv.Itoa(len(f.tags[id]))}
		for k, v := range f.tags[id] {
			attrs["tags."+k] = v
		}
		checks = append(checks, resource.TestCheckTypeSetElemAttr(name, "identifiers.*", id), resource.TestCheckTypeSetElemNestedAttrs(name, "workspaces.*", attrs))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// Adapted from the SDK's api_workspaces_filters{,_integration}_test.go.
// The SDK's private test helpers are unavailable to downstream packages.
// Keep live mutations here. All list/filter assertions go through Terraform.

const (
	filterOrgEnv     = "HARNESS_IACM_TEST_ORG_ID"
	filterProjectEnv = "HARNESS_IACM_TEST_PROJECT_ID"
)

type filterScope struct{ account, org, project string }

// These IDs appear both in URL paths and in generated Terraform configuration.
var filterID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func filterScopeFromEnv() (filterScope, error) {
	s := filterScope{account: os.Getenv("HARNESS_ACCOUNT_ID"), org: os.Getenv(filterOrgEnv), project: os.Getenv(filterProjectEnv)}
	if !filterID.MatchString(s.org) || !filterID.MatchString(s.project) {
		return filterScope{}, fmt.Errorf("%s and %s are required and must be valid identifiers", filterOrgEnv, filterProjectEnv)
	}
	if !filterID.MatchString(s.account) {
		return filterScope{}, fmt.Errorf("HARNESS_ACCOUNT_ID is required and must be a valid identifier")
	}
	return s, nil
}

// Both NextGen and Harness Code use the same boundary, including during cleanup.
// Do not use the SDK debug transport here: one POST contains the inline key.
func (s filterScope) configureHTTP(c *retryablehttp.Client) {
	c.RetryMax = 2
	c.CheckRetry = retryWorkspaceFixtureRequest
	c.Backoff = func(minWait, maxWait time.Duration, attempt int, resp *http.Response) time.Duration {
		return min(10*time.Second, retryablehttp.DefaultBackoff(minWait, maxWait, attempt, resp))
	}
	c.Logger = nil
	c.HTTPClient = &http.Client{
		Timeout:       45 * time.Second,
		Transport:     filterTransport{s, http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// A failed execution-status read does not mean the pipeline failed. Retry
// transient reads and scoped cleanup only. Never replay a create, update or
// pipeline start. Every attempt still passes through filterTransport.
func retryWorkspaceFixtureRequest(ctx context.Context, resp *http.Response, err error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var method string
	if err != nil {
		// When no response arrived, net/http carries the method in url.Error.Op.
		var reqErr *url.Error
		if !errors.As(err, &reqErr) {
			return false, nil
		}
		method = strings.ToUpper(reqErr.Op)
		var opErr *net.OpError
		if !reqErr.Timeout() && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.As(err, &opErr) {
			return false, nil
		}
	} else if resp != nil && resp.Request != nil {
		method = resp.Request.Method
	}
	if method != http.MethodGet && method != http.MethodDelete {
		return false, nil
	}
	return retryablehttp.DefaultRetryPolicy(ctx, resp, err)
}

type filterTransport struct {
	scope filterScope
	next  http.RoundTripper
}

func (g filterTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	current, err := filterScopeFromEnv()
	if err == nil && current == g.scope && g.scope.allows(r) {
		return g.next.RoundTrip(r)
	}
	if r.Body != nil {
		_ = r.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("blocked IACM test request: scope changed or request does not match the run's account, organization and project")
}

func (s filterScope) allows(r *http.Request) bool {
	base, _ := url.Parse(utils.BaseUrl)
	p, ok := strings.CutPrefix(r.URL.Path, base.Path+"/")
	if !ok || r.URL.Scheme != base.Scheme || r.URL.Host != base.Host || r.Host != "" && r.Host != base.Host ||
		r.URL.User != nil || path.Clean(p) != p || r.URL.EscapedPath() != r.URL.Path {
		return false
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	matches := func(k, want string) bool { return len(q[k]) == 1 && q.Get(k) == want }
	// IACM uses the account header and embeds the scope in the URL.
	ws := "iacm/api/orgs/" + s.org + "/projects/" + s.project + "/workspaces"
	if p == ws || strings.HasPrefix(p, ws+"/") {
		return len(r.Header.Values("Harness-Account")) == 1 && r.Header.Get("Harness-Account") == s.account &&
			!q.Has("accountIdentifier") && !q.Has("orgIdentifier") && !q.Has("projectIdentifier")
	}
	if !matches("accountIdentifier", s.account) {
		return false
	}
	// UpdateVariable is the only request with scope exclusively in the JSON body.
	if r.Method == http.MethodPut && p == "ng/api/variables" {
		return !q.Has("orgIdentifier") && !q.Has("projectIdentifier") && s.matchesBody(r, "variable")
	}
	if !matches("orgIdentifier", s.org) || !matches("projectIdentifier", s.project) {
		return false
	}
	switch {
	case r.Method == http.MethodPost && p == "ng/api/v2/secrets":
		return s.matchesBody(r, "secret")
	case r.Method == http.MethodPost && p == "pipeline/api/pipelines/v2":
		return s.matchesBody(r, "pipeline")
	case p == "code/api/v1/repos", strings.HasPrefix(p, "code/api/v1/repos/"),
		strings.HasPrefix(p, "pipeline/api/pipelines/"), strings.HasPrefix(p, "pipeline/api/pipeline/execute/"),
		strings.HasPrefix(p, "ng/api/v2/secrets/"), strings.HasPrefix(p, "ng/api/variables/"):
		return true
	default:
		return false
	}
}

// Inspect a copy so the SDK can still send the original body unchanged.
func (s filterScope) matchesBody(r *http.Request, field string) bool {
	if r.GetBody == nil {
		return false
	}
	body, err := r.GetBody()
	if err != nil {
		return false
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	var payload map[string]struct {
		Org     string `json:"orgIdentifier"`
		Project string `json:"projectIdentifier"`
	}
	return err == nil && json.Unmarshal(data, &payload) == nil && payload[field].Org == s.org && payload[field].Project == s.project
}

type workspaceFilterFixture struct {
	client *nextgen.APIClient
	filterScope
	prefix        string
	commit        string
	secretCreated bool
	checkFailed   bool
	journal       *os.File
}

func (f *workspaceFilterFixture) openJournal(t *testing.T, dir string) {
	t.Helper()
	if dir == "" {
		return
	}
	now := time.Now()
	dir = strings.ReplaceAll(dir, "<MM-dd-hh-mm-ss>", now.Format("01-02-15-04-05"))
	require.NoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, f.prefix+"-"+now.Format("01-02-15-04-05")+".jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	f.journal = file
	t.Logf("IACM resource journal: %s", path)
	t.Cleanup(func() {
		outcome := "passed"
		if t.Failed() || f.checkFailed {
			outcome = "failed"
		}
		f.record(t, outcome, "run", f.prefix)
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
}

// Persist intent before each create so interrupted runs can be reconciled.
// Never record headers, request bodies, response bodies or raw errors.
func (f *workspaceFilterFixture) record(t *testing.T, event, kind, id string) {
	t.Helper()
	t.Logf("%s/%s %s %s %s", f.org, f.project, event, kind, id)
	if f.journal == nil {
		return
	}
	err := json.NewEncoder(f.journal).Encode(map[string]string{
		"time": time.Now().Format(time.RFC3339Nano), "run": f.prefix, "account": f.account,
		"org": f.org, "project": f.project, "event": event, "kind": kind, "id": id,
	})
	if err == nil {
		err = f.journal.Sync()
	}
	if err != nil {
		t.Errorf("resource journal write failed: %v", err)
		// Never start a new resource if its identity could not be recorded.
		if event == "creating" || event == "planned" || event == "started" {
			t.FailNow()
		}
	}
}

func (f *workspaceFilterFixture) deleted(t *testing.T, kind, id string, err error) {
	t.Helper()
	if err != nil {
		f.record(t, "cleanup_failed", kind, id)
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			// Do not include the URL, headers or payload in cleanup diagnostics.
			t.Errorf("cleanup %s %s: %s failed: %v", kind, id, requestErr.Op, requestErr.Err)
		} else {
			t.Errorf("could not delete %s %s (%T)", kind, id, err)
		}
		return
	}
	f.record(t, "deleted", kind, id)
}

func (f *workspaceFilterFixture) variable(ctx context.Context, id string) (*nextgen.VariableDto, error) {
	result, resp, err := f.client.VariablesApi.GetVariable(ctx, id, f.account, &nextgen.VariablesApiGetVariableOpts{
		OrgIdentifier: optional.NewString(f.org), ProjectIdentifier: optional.NewString(f.project),
	})
	if resp != nil {
		switch resp.StatusCode {
		case http.StatusNotFound:
			return nil, nil
		case http.StatusBadRequest:
			// Harness can report a missing variable as a validation error.
			// Only accept the exact lookup miss for this ID and scope.
			missing := fmt.Sprintf("Variable with identifier [%s] in project [%s] and org [%s] not found", id, f.project, f.org)
			if err != nil && err.Error() == missing {
				return nil, nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if result.Data == nil || result.Data.Variable == nil {
		return nil, fmt.Errorf("missing variable response for %s", id)
	}
	v := result.Data.Variable
	if v.Identifier != id || v.OrgIdentifier != f.org || v.ProjectIdentifier != f.project || v.Description != f.prefix || !strings.HasPrefix(id, f.prefix) {
		return nil, fmt.Errorf("refusing to touch variable %s outside this run", id)
	}
	return v, nil
}

// A successful DELETE can omit data or the entire response body. Check the
// scoped resource itself, even when the SDK decoded a true acknowledgement.
func (f *workspaceFilterFixture) deleteAndVerifyVariable(ctx context.Context, id string) error {
	_, resp, err := f.client.VariablesApi.DeleteVariable(ctx, f.account, id, &nextgen.VariablesApiDeleteVariableOpts{
		OrgIdentifier: optional.NewString(f.org), ProjectIdentifier: optional.NewString(f.project),
	})
	if resp == nil {
		return fmt.Errorf("DELETE returned no response (%T)", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("DELETE returned HTTP %d", resp.StatusCode)
	}
	remaining, lookupErr := f.variable(ctx, id)
	if lookupErr != nil {
		return fmt.Errorf("DELETE returned HTTP %d, verification GET failed (%T)", resp.StatusCode, lookupErr)
	}
	if remaining != nil {
		return fmt.Errorf("variable still present after DELETE returned HTTP %d", resp.StatusCode)
	}
	return nil
}

type workspaceFilterResources struct {
	*workspaceFilterFixture
	tags map[string]map[string]string
}

// Keep names distinct from identifiers for the search_term checks. Pipeline
// marker variables retain the SDK's <prefix>[ab]var naming contract.
func (f *workspaceFilterFixture) workspaceID(suffix string) string {
	return f.prefix + "-node-" + suffix
}

func (f *workspaceFilterFixture) markerID(id string) string {
	return f.prefix + strings.TrimPrefix(id, f.prefix+"-node-") + "var"
}

func (f *workspaceFilterFixture) workspaceName(id string) string {
	names := map[string]string{"a": "ServiceA API", "b": "ServiceA Worker", "c": "ServiceB API", "d": "ServiceB Worker"}
	return f.prefix + "-" + names[strings.TrimPrefix(id, f.prefix+"-node-")]
}

// Create the repository and four workspaces once. Each creation registers its cleanup.
func setupWorkspaceResources(t *testing.T, scope filterScope, prefix, key string) *workspaceFilterResources {
	t.Helper()
	cfg := nextgen.NewConfiguration()
	cfg.BasePath = utils.BaseUrl
	scope.configureHTTP(cfg.HTTPClient)
	cfg.AddDefaultHeader("x-api-key", key)
	f := &workspaceFilterFixture{client: nextgen.NewAPIClient(cfg), filterScope: scope, prefix: prefix}
	f.openJournal(t, os.Getenv("HARNESS_IACM_TEST_LOG_PATH"))
	f.record(t, "started", "run", f.prefix)
	f.createRepository(t, key)
	// Registered before the workspaces so cleanup removes references first.
	t.Cleanup(func() {
		if f.secretCreated {
			f.deleteSecret(t)
		}
	})
	a, b, c, d := f.workspaceID("a"), f.workspaceID("b"), f.workspaceID("c"), f.workspaceID("d")
	tags := map[string]map[string]string{
		a: {"env": "prod", "team": "platform"},
		b: {"env": "dev", "team": "sre"},
		c: {"env": "prod", "region": "east"},
		d: {},
	}
	for _, id := range []string{a, b, c, d} {
		f.createWorkspace(t, id, tags[id])
		f.waitForStatus(t, id, "inactive")
	}
	return &workspaceFilterResources{workspaceFilterFixture: f, tags: tags}
}

// Leave a active, b drifted, and c and d inactive.
func (f *workspaceFilterResources) setupWorkspaceStatuses(t *testing.T, key string) {
	t.Helper()
	a, b := f.workspaceID("a"), f.workspaceID("b")
	f.createSecret(t, key)
	for _, id := range []string{a, b} {
		f.enableProvider(t, id, f.tags[id])
		f.trackVariable(t, f.markerID(id))
	}
	f.pipeline(t, "apply", a, b)
	f.waitForStatus(t, a, "active")
	f.waitForStatus(t, b, "active")
	f.checkVariable(t, f.markerID(a), "original", "created")
	f.checkVariable(t, f.markerID(b), "original", "created")
	f.changeVariable(t, f.markerID(b))
	f.checkVariable(t, f.markerID(b), "outsideTerraform", "verified")
	f.pipeline(t, "detect-drift", b)
	f.waitForStatus(t, b, "drifted")
}

func (f *workspaceFilterResources) recoverDrift(t *testing.T) {
	t.Helper()
	b := f.workspaceID("b")
	f.pipeline(t, "apply", b)
	f.waitForStatus(t, b, "active")
	f.checkVariable(t, f.markerID(b), "original", "restored")
}

func (f *workspaceFilterResources) changeTerraformVersion(t *testing.T) {
	t.Helper()
	c := f.workspaceID("c")
	// An explicit change to the Terraform version moves an inactive workspace to apply_needed.
	update := nextgen.IacmUpdateWorkspaceRequestBody{
		Name: f.workspaceName(c), Provisioner: "terraform", ProvisionerVersion: "1.5.7",
		Repository: f.prefix, RepositorySha: f.commit, RepositoryPath: ".", Tags: f.tags[c],
		TerraformVariables: map[string]nextgen.IacmVariable{}, EnvironmentVariables: map[string]nextgen.IacmVariable{},
		ProviderConnectors: []nextgen.VariableSetConnector{},
	}
	_, _, err := f.client.WorkspaceApi.WorkspacesUpdateWorkspace(t.Context(), update, f.account, f.org, f.project, c)
	require.NoError(t, err)
	f.record(t, "updated", "workspace", c)
	f.waitForStatus(t, c, "apply_needed")
}

func (f *workspaceFilterFixture) createRepository(t *testing.T, key string) {
	t.Helper()
	cfg := code.NewConfiguration()
	cfg.AddDefaultHeader("x-api-key", key)
	cfg.BasePath = utils.BaseUrl + "/code/api/v1"
	f.filterScope.configureHTTP(cfg.HTTPClient)
	repos := code.NewAPIClient(cfg).RepositoryApi
	org, project := optional.NewString(f.org), optional.NewString(f.project)
	f.record(t, "creating", "repository", f.prefix)
	_, _, err := repos.CreateRepository(t.Context(), f.account, &code.RepositoryApiCreateRepositoryOpts{
		OrgIdentifier: org, ProjectIdentifier: project, Body: optional.NewInterface(code.OpenapiCreateRepositoryRequest{
			Identifier: f.prefix, DefaultBranch: "main", Readme: true,
		}),
	})
	require.NoError(t, err, "create repository %s", f.prefix)
	t.Cleanup(func() {
		_, _, err := repos.DeleteRepository(context.Background(), f.account, f.prefix, &code.RepositoryApiDeleteRepositoryOpts{OrgIdentifier: org, ProjectIdentifier: project})
		f.deleted(t, "repository", f.prefix, err)
	})
	f.record(t, "created", "repository", f.prefix)
	mainTF := fmt.Sprintf(`terraform {
  required_providers {
    harness = {
      source  = "harness/harness"
      version = "0.48.0"
    }
  }
}

provider "harness" {}

variable "marker_id" {
  type = string
  validation {
    condition     = can(regex("^%s[ab]var$", var.marker_id))
    error_message = "Expected this run's variable ID."
  }
}

resource "harness_platform_variables" "marker" {
  identifier  = var.marker_id
  name        = var.marker_id
  description = %q
  org_id      = %q
  project_id  = %q
  type        = "String"

  spec {
    value_type  = "FIXED"
    fixed_value = "original"
  }
}
`, f.prefix, f.prefix, f.org, f.project)
	action, encoding := code.CREATE_GitFileAction, code.UTF8_EnumContentEncodingType
	commit, _, err := repos.CommitFiles(t.Context(), f.account, f.prefix, &code.RepositoryApiCommitFilesOpts{
		OrgIdentifier: org, ProjectIdentifier: project, Body: optional.NewInterface(code.OpenapiCommitFilesRequest{
			Branch: "main", Title: "Add Terraform workspace fixture", Actions: []code.RepoCommitFileAction{
				{Action: &action, Encoding: &encoding, Path: "main.tf", Payload: mainTF},
			},
		}),
	})
	require.NoError(t, err, "commit main.tf")
	require.NotEmpty(t, commit.CommitId)
	f.commit = commit.CommitId
	f.record(t, "created", "commit", f.commit)
}

func (f *workspaceFilterFixture) createWorkspace(t *testing.T, id string, tags map[string]string) {
	t.Helper()
	body := nextgen.IacmCreateWorkspaceRequestBody{
		Identifier: id, Name: f.workspaceName(id), Provisioner: "terraform", ProvisionerVersion: "1.5.6",
		Repository: f.prefix, RepositorySha: f.commit, RepositoryPath: ".", Tags: tags,
		TerraformVariables: map[string]nextgen.IacmVariable{}, EnvironmentVariables: map[string]nextgen.IacmVariable{},
		ProviderConnectors: []nextgen.VariableSetConnector{},
	}
	f.record(t, "creating", "workspace", id)
	_, _, err := f.client.WorkspaceApi.WorkspacesCreateWorkspace(t.Context(), body, f.account, f.org, f.project)
	require.NoError(t, err, "create workspace %s", id)
	t.Cleanup(func() {
		_, err := f.client.WorkspaceApi.WorkspacesDestroyWorkspace(context.Background(), f.org, f.project, id, f.account)
		f.deleted(t, "workspace", id, err)
	})
	f.record(t, "created", "workspace", id)
}

func (f *workspaceFilterFixture) waitForStatus(t *testing.T, id, want string) {
	t.Helper()
	var last string
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		ws, _, err := f.client.WorkspaceApi.WorkspacesShowWorkspace(ctx, f.org, f.project, id, f.account)
		require.NoError(t, err)
		last = ws.Status
		if last == want {
			f.record(t, want, "workspace", id)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	t.Fatalf("workspace %s expected %s, last status %s", id, want, last)
}

func (f *workspaceFilterFixture) pipeline(t *testing.T, command string, workspaces ...string) {
	t.Helper()
	id := f.prefix + strings.ReplaceAll(command, "-", "") + strings.TrimPrefix(workspaces[0], f.prefix+"-node-")
	type object = map[string]any
	var stages []object
	for _, ws := range workspaces {
		var steps []object
		for _, cmd := range []string{"init", "plan", command} {
			stepID := strings.ReplaceAll(cmd, "-", "_")
			steps = append(steps, object{"step": object{
				"identifier": stepID, "name": stepID, "type": "IACMTerraformPlugin",
				"timeout": "5m", "spec": object{"command": cmd},
			}})
		}
		stages = append(stages, object{"stage": object{
			"identifier": strings.ReplaceAll(ws, "-", "_"), "name": ws, "type": "IACM",
			"spec": object{
				"workspace": ws,
				"platform":  object{"os": "Linux", "arch": "Amd64"},
				"runtime":   object{"type": "Cloud", "spec": object{}},
				"execution": object{"steps": steps},
			},
		}})
	}
	body, err := json.Marshal(object{"pipeline": object{
		"identifier": id, "name": id, "orgIdentifier": f.org, "projectIdentifier": f.project, "stages": stages,
	}})
	require.NoError(t, err)
	ctx := t.Context()
	f.record(t, "creating", "pipeline", id)
	_, _, err = f.client.PipelinesApi.PostPipelineV2(ctx, string(body), f.account, f.org, f.project, nil)
	require.NoError(t, err, "create pipeline %s", id)
	t.Cleanup(func() {
		_, _, err := f.client.PipelinesApi.DeletePipeline(context.Background(), f.account, f.org, f.project, id, nil)
		f.deleted(t, "pipeline", id, err)
	})
	f.record(t, "created", "pipeline", id)
	run, _, err := f.client.ExecuteApi.PostPipelineExecuteWithInputSetYaml(ctx, f.account, f.org, f.project, "IACM", id,
		&nextgen.ExecuteApiPostPipelineExecuteWithInputSetYamlOpts{Body: optional.NewInterface("{}")})
	require.NoError(t, err, "execute pipeline %s", id)
	require.NotNil(t, run.Data)
	require.NotNil(t, run.Data.PlanExecution)
	execution := run.Data.PlanExecution.Uuid
	require.NotEmpty(t, execution)
	f.record(t, "started", "execution", execution)
	t.Logf("pipeline %s execution %s", id, execution)
	var last string
	pollCtx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	for {
		select {
		case <-pollCtx.Done():
			t.Fatalf("pipeline %s execution %s stopped polling (last status %q): %v", id, execution, last, pollCtx.Err())
		case <-time.After(10 * time.Second):
		}
		result, _, err := f.client.ExecutionDetailsApi.GetExecutionDetail(pollCtx, f.account, f.org, f.project, execution, nil)
		require.NoError(t, err, "poll pipeline %s execution %s (last status %q)", id, execution, last)
		require.NotNil(t, result.Data)
		require.NotNil(t, result.Data.PipelineExecutionSummary)
		if status := result.Data.PipelineExecutionSummary.Status; status != last {
			last = status
			f.record(t, last, "execution", execution)
		}
		switch strings.ToLower(last) {
		case "success", "succeeded":
			return
		case "failed", "failure":
			// Harness reports detected drift as a failed step. The caller
			// must still verify the transition from active to drifted.
			if command == "detect-drift" {
				return
			}
			fallthrough
		case "errored", "aborted", "expired", "rejected", "terminated", "skipped":
			t.Fatalf("pipeline %s execution %s ended with %s", id, execution, last)
		}
	}
}

func (f *workspaceFilterFixture) createSecret(t *testing.T, key string) {
	t.Helper()
	id := f.prefix + "key"
	secret := &nextgen.Secret{Type_: nextgen.SecretTypes.SecretText, Identifier: id, Name: id,
		OrgIdentifier: f.org, ProjectIdentifier: f.project,
		Text: &nextgen.SecretTextSpec{Type_: nextgen.SecretSpecTypes.Text, ValueType: nextgen.SecretTextValueTypes.Inline,
			SecretManagerIdentifier: "harnessSecretManager", Value: key}}
	f.record(t, "creating", "secret", id)
	_, resp, err := f.client.SecretsApi.PostSecret(t.Context(), nextgen.SecretRequestWrapper{Secret: secret}, f.account, &nextgen.SecretsApiPostSecretOpts{
		OrgIdentifier: optional.NewString(f.org), ProjectIdentifier: optional.NewString(f.project),
	})
	// An accepted POST may still fail client-side decoding. Schedule deletion even then.
	if resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		f.secretCreated = true
		f.record(t, "created", "secret", id)
	}
	if err != nil || !f.secretCreated {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("create project secret %s failed (HTTP %d)", id, status)
	}
}

func (f *workspaceFilterFixture) deleteSecret(t *testing.T) {
	id := f.prefix + "key"
	result, _, err := f.client.SecretsApi.DeleteSecretV2(context.Background(), id, f.account, &nextgen.SecretsApiDeleteSecretV2Opts{
		OrgIdentifier: optional.NewString(f.org), ProjectIdentifier: optional.NewString(f.project),
	})
	if err == nil && !result.Data {
		err = fmt.Errorf("secret deletion was not confirmed")
	}
	f.deleted(t, "secret", id, err)
}

func (f *workspaceFilterFixture) enableProvider(t *testing.T, id string, tags map[string]string) {
	t.Helper()
	update := nextgen.IacmUpdateWorkspaceRequestBody{
		Name: f.workspaceName(id), Provisioner: "terraform", ProvisionerVersion: "1.5.6",
		Repository: f.prefix, RepositorySha: f.commit, RepositoryPath: ".", Tags: tags,
		TerraformVariables: map[string]nextgen.IacmVariable{
			"marker_id": {Key: "marker_id", Value: f.markerID(id), ValueType: "string"},
		},
		EnvironmentVariables: map[string]nextgen.IacmVariable{
			"HARNESS_ACCOUNT_ID":       {Key: "HARNESS_ACCOUNT_ID", Value: f.account, ValueType: "string"},
			"HARNESS_PLATFORM_API_KEY": {Key: "HARNESS_PLATFORM_API_KEY", Value: f.prefix + "key", ValueType: "secret"},
		},
		ProviderConnectors: []nextgen.VariableSetConnector{},
	}
	_, _, err := f.client.WorkspaceApi.WorkspacesUpdateWorkspace(t.Context(), update, f.account, f.org, f.project, id)
	require.NoError(t, err, "configure %s", id)
	f.record(t, "configured", "workspace", id)
}

// Register before launching Terraform. A failed pipeline can still have
// created a variable. Delete only an exact, project-scoped ownership match.
func (f *workspaceFilterFixture) trackVariable(t *testing.T, id string) {
	t.Helper()
	existing, err := f.variable(t.Context(), id)
	require.NoError(t, err)
	require.Nil(t, existing, "variable already exists")
	f.record(t, "planned", "variable", id)
	t.Cleanup(func() {
		ctx := context.Background()
		v, err := f.variable(ctx, id)
		if err == nil && v == nil {
			f.record(t, "absent", "variable", id)
			return
		}
		if err == nil {
			f.record(t, "found", "variable", id)
			err = f.deleteAndVerifyVariable(ctx, id)
			if err != nil {
				t.Logf("variable %s: %v", id, err)
			}
		}
		f.deleted(t, "variable", id, err)
	})
}

func (f *workspaceFilterFixture) checkVariable(t *testing.T, id, want, event string) {
	t.Helper()
	v, err := f.variable(t.Context(), id)
	require.NoError(t, err)
	require.NotNil(t, v)
	require.NotNil(t, v.Spec)
	require.Equal(t, want, v.Spec.FixedValue)
	f.record(t, event, "variable", id)
}

func (f *workspaceFilterFixture) changeVariable(t *testing.T, id string) {
	t.Helper()
	v, err := f.variable(t.Context(), id)
	require.NoError(t, err)
	require.NotNil(t, v)
	require.NotNil(t, v.Spec)
	v.Spec.FixedValue = "outsideTerraform"
	_, _, err = f.client.VariablesApi.UpdateVariable(t.Context(), nextgen.VariableRequestDto{Variable: v}, f.account)
	require.NoError(t, err)
	f.record(t, "changed", "variable", id)
}
