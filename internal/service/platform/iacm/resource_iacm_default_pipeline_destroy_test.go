/*
IaCM Workspace Destroy Settings — Terraform Resource Tests (TestAccResourceIacmDefaultPipelineDestroyWorkspace)

# Required env vars for acceptance tests:

	export TF_ACC=1
	export HARNESS_ACC_ALLOW_DESTRUCTIVE=yes
	export HARNESS_ACCOUNT_ID='<account-id>'
	export HARNESS_PLATFORM_API_KEY='<pat-or-sa-key>'
	export HARNESS_IACM_TEST_ORG_ID='<org-id>'
	export HARNESS_IACM_TEST_PROJECT_ID='<project-id>'

	# Optional: write a per-run JSONL resource journal for interrupted runs
	export HARNESS_IACM_TEST_LOG_PATH=/tmp/hsf181-tf

	# Verify env vars are set (without revealing values):
	for v in TF_ACC HARNESS_ACC_ALLOW_DESTRUCTIVE HARNESS_ACCOUNT_ID HARNESS_PLATFORM_API_KEY HARNESS_IACM_TEST_ORG_ID HARNESS_IACM_TEST_PROJECT_ID; do
	  if [ -n "${!v}" ]; then echo "$v=(set)"; else echo "$v=(MISSING)"; fi
	done

# Run all 12 supported acceptance cases from the terraform-provider-harness root:

	unset SINGLE_TEST
	go test ./internal/service/platform/iacm \
	  -run '^TestAccResourceIacmDefaultPipelineDestroyWorkspace$' -v -count=1 -timeout=30m

# Run one acceptance case locally:

	SINGLE_TEST=ImportResourceTest go test ./internal/service/platform/iacm \
	  -run '^TestAccResourceIacmDefaultPipelineDestroyWorkspace$' -v -count=1 -timeout=10m

# Run all unit tests without Harness credentials:

	go test ./internal/service/platform/iacm \
	  -run '^TestUnitResourceIacmDefaultPipelineDestroyWorkspace' -v -count=1

# Test execution order:

	Missing required variables or opt-in flags cause the suite to skip before setup.
	Use a dedicated project with Harness Code and IaCM enabled. Even for one case,
	destroyTestResources.setup in resource_iacm_default_pipeline_destroy_test.go creates
	one private repository and two Terraform workspaces (a and b) through the SDK.
	Each suite owns its resources. The workspaces use placeholder destroy pipeline
	IDs. No test creates or runs a pipeline.
	The cases run in the order below. Each lifecycle case starts by applying
	a 30-day TTL on workspace a with deletion two days after destruction.
	Removing the Terraform resource disables the schedule and keeps the pipeline.
	Cleanup disables schedules, deletes the workspaces and removes the repository.
	Check the journal for hsf181tf identifiers if the run is interrupted.

Acceptance tests:

	CreateResourceTest
	  Set a 30-day TTL and a two-day deletion delay. Verify the workspace override,
	  assigned pipeline and both delays in Terraform state and the API response.
	ReadResourceTest
	  Refresh the resource. Verify that both delays and the pipeline are unchanged.
	UpdateResourceTest
	  Set destruction and deletion dates 35 and 37 days from today in UTC.
	  Verify both dates, cleared delays and the original resource ID.
	DeleteResourceTest
	  Remove the resource. Verify enabled=false, source=disabled and the original
	  workspace destroy pipeline assignment.
	CreateUpdateDeleteResourceTest
	  Set enable=false and then remove the resource. Verify that the workspace
	  remains opted out after both operations.
	ImportResourceTest
	  Import using org/project/workspace/terraform and compare the imported state
	  with the original state.
	IdempotencyResourceTest
	  Plan the same configuration again. Expect an empty plan.
	ExternalDeleteResourceTest
	  Disable the schedule through the SDK. Expect Terraform to detect the change.
	ExternalUpdateResourceTest
	  Change the TTL to 45 days through the SDK. Expect a non-empty plan on refresh.
	ForceNewResourceTest
	  Switch workspace_id from a to b. Verify the schedule is disabled on a
	  and a 30-day TTL on b keeps the workspace after destruction.
	InvalidConfigurationResourceTest
	  Supply both a destroy delay and a destroy date. Expect a validation error.
	APIErrorResourceTest
	  Skipped. Unit tests simulate HTTP failures.
	AsyncResourceTest
	  Skipped. The settings API processes writes synchronously.
	TimeoutResourceTest
	  Skipped. The resourcebuilder/v1 tests cover polling deadlines.
	ImportNonExistentResourceTest
	  Import a well-formed ID for a missing workspace. Expect an import error.

Unit tests (in-memory HTTP transport):

	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceValidation
	  Check required fields, invalid and past dates, deletion on or before
	  destruction, and conflicting schedules.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceExpiredDates
	  Verify unchanged expired dates produce an empty plan. Check disabling,
	  re-enabling, rescheduling, date format and deletion order.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceLifecycle
	  Verify delay and date payloads, workspace retention and removal.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceDisable
	  Preserve the configured delay when enable=false.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceAssignment
	  Check the effective destroy pipeline before writing settings.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceSinglePoll
	  Report a stale read after one poll and retain the ID.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceRead
	  Check every mapped field, including schedule removal after an external
	  opt-out. Verify ownership, missing workspaces and access errors.
	TestUnitResourceIacmDefaultPipelineDestroyWorkspaceImport
	  Parse the four-part ID and reject malformed IDs.
*/
package iacm_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/code"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/iacm"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

// Acceptance tests

const destroyAddress = "harness_platform_iacm_default_pipeline_destroy.test"

type destroyTestResources struct {
	org, project, repo, first, second string
	journal                           *os.File
	suite                             *testing.T
}

func newDestroyTestResources() *destroyTestResources {
	id := "hsf181tf" + strings.ToLower(rand.Text()[:12])
	return &destroyTestResources{org: os.Getenv("HARNESS_IACM_TEST_ORG_ID"), project: os.Getenv("HARNESS_IACM_TEST_PROJECT_ID"), repo: id, first: id + "a", second: id + "b"}
}

func (p *destroyTestResources) requiredEnv() []string {
	return []string{"HARNESS_ACCOUNT_ID", "HARNESS_PLATFORM_API_KEY", "HARNESS_IACM_TEST_ORG_ID", "HARNESS_IACM_TEST_PROJECT_ID"}
}

func (p *destroyTestResources) serializerKey() string {
	return "iacm-destroy/" + p.org + "/" + p.project
}

func destroyDebug() contractv1.DebugSettings {
	var debug contractv1.DebugSettings
	if name := os.Getenv("SINGLE_TEST"); name != "" {
		debug.RunOnlyTests = []contractv1.TestName{contractv1.TestName(name)}
	}
	return debug
}

func (p *destroyTestResources) openJournal(t *testing.T) {
	t.Helper()
	dir := os.Getenv("HARNESS_IACM_TEST_LOG_PATH")
	if dir == "" {
		return
	}
	stamp := time.Now().Format("01-02-15-04-05")
	dir = strings.ReplaceAll(dir, "<MM-dd-hh-mm-ss>", stamp)
	require.NoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, p.repo+"-"+stamp+".jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	p.journal, p.suite = file, t
	t.Logf("IaCM destroy settings journal: %s", path)
	// Register first so the run outcome includes all cleanup attempts.
	t.Cleanup(func() {
		p.record(destroyTestOutcome(t), "run", p.repo)
		if err := file.Close(); err != nil {
			t.Errorf("close destroy settings journal: %v", err)
		}
	})
	p.record("started", "run", p.repo)
}

func destroyTestOutcome(t *testing.T) string {
	if t.Failed() {
		return "failed"
	}
	if t.Skipped() {
		return "skipped"
	}
	return "passed"
}

func (p *destroyTestResources) testCase(t *testing.T) resource.TestCase {
	if p.journal != nil {
		p.record("started", "contract", t.Name())
		t.Cleanup(func() { p.record(destroyTestOutcome(t), "contract", t.Name()) })
	}
	return acctest.GetNewResourceTestCase(t)
}

// Persist creation intent before making the API call. Logging failures must
// never prevent cleanup of resources already created.
func (p *destroyTestResources) record(event, kind, id string) {
	if p.journal == nil {
		return
	}
	err := json.NewEncoder(p.journal).Encode(map[string]string{
		"time": time.Now().Format(time.RFC3339Nano), "run": p.repo, "suite": p.suite.Name(),
		"account": os.Getenv("HARNESS_ACCOUNT_ID"), "org": p.org, "project": p.project,
		"event": event, "kind": kind, "id": id,
	})
	if err == nil {
		err = p.journal.Sync()
	}
	if err != nil {
		p.suite.Errorf("write destroy settings journal: %v", err)
		if kind == "run" && event == "started" || event == "creating" {
			p.suite.FailNow()
		}
	}
}

func (p *destroyTestResources) setup(t *testing.T) error {
	acctest.TestAccPreCheck(t)
	p.openJournal(t)
	session := acctest.TestAccGetApiClientFromProvider()
	repos, repoCtx := session.GetCodeClientWithContext(context.Background())
	c, ctx := session.GetPlatformClient()
	org, project := optional.NewString(p.org), optional.NewString(p.project)
	t.Logf("Creating temporary repository %s and workspaces %s, %s in %s/%s", p.repo, p.first, p.second, p.org, p.project)
	p.record("creating", "repository", p.repo)
	_, _, err := repos.RepositoryApi.CreateRepository(repoCtx, c.AccountId, &code.RepositoryApiCreateRepositoryOpts{
		OrgIdentifier: org, ProjectIdentifier: project, Body: optional.NewInterface(code.OpenapiCreateRepositoryRequest{Identifier: p.repo, DefaultBranch: "main", Readme: true, IsPublic: false}),
	})
	if err != nil {
		p.record("create_failed", "repository", p.repo)
		return fmt.Errorf("create repository %s: %w", p.repo, err)
	}
	t.Cleanup(func() {
		_, _, err := repos.RepositoryApi.DeleteRepository(repoCtx, c.AccountId, p.repo, &code.RepositoryApiDeleteRepositoryOpts{OrgIdentifier: org, ProjectIdentifier: project})
		if err != nil {
			p.record("cleanup_failed", "repository", p.repo)
			t.Errorf("delete repository %s: %v", p.repo, err)
			return
		}
		p.record("deleted", "repository", p.repo)
	})
	p.record("created", "repository", p.repo)
	for _, id := range []string{p.first, p.second} {
		body := nextgen.IacmCreateWorkspaceRequestBody{
			Identifier: id, Name: id, Provisioner: "terraform", ProvisionerVersion: "1.5.6", Repository: p.repo, RepositoryBranch: "main",
			ProviderConnectors:   []nextgen.VariableSetConnector{},
			TerraformVariables:   map[string]nextgen.IacmVariable{},
			EnvironmentVariables: map[string]nextgen.IacmVariable{},
			DefaultPipelines:     map[string]nextgen.IacmDefaultPipelineOverride{"destroy": {WorkspacePipeline: id + "destroy"}},
		}
		p.record("creating", "workspace", id)
		if _, _, err := c.WorkspaceApi.WorkspacesCreateWorkspace(ctx, body, c.AccountId, p.org, p.project); err != nil {
			p.record("create_failed", "workspace", id)
			return fmt.Errorf("create workspace %s: %w", id, err)
		}
		t.Cleanup(func() {
			if err := p.disable(id); err != nil {
				t.Errorf("disable schedule for %s: %v", id, err)
			}
			if _, err := c.WorkspaceApi.WorkspacesDestroyWorkspace(ctx, p.org, p.project, id, c.AccountId); err != nil {
				p.record("cleanup_failed", "workspace", id)
				t.Errorf("delete workspace %s: %v", id, err)
				return
			}
			p.record("deleted", "workspace", id)
		})
		p.record("created", "workspace", id)
	}
	return nil
}

func (p *destroyTestResources) disable(ws string) error {
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	_, _, err := c.WorkspaceApi.DisableIacmWorkspaceDestroySettings(ctx, c.AccountId, p.org, p.project, ws, "terraform")
	if err != nil {
		p.record("disable_failed", "destroy_settings", ws)
	} else {
		p.record("disabled", "destroy_settings", ws)
	}
	return err
}

func (p *destroyTestResources) schedule(ws string, cfg nextgen.IacmWorkspaceDestroySettingsRequest) error {
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	cfg.PipelineId, cfg.Provisioner = ws+"destroy", "terraform"
	_, _, err := c.WorkspaceApi.UpsertIacmWorkspaceDestroySettings(ctx, c.AccountId, p.org, p.project, ws, cfg)
	if err != nil {
		p.record("schedule_failed", "destroy_settings", ws)
	} else {
		p.record("upserted", "destroy_settings", ws)
	}
	return err
}

func (p *destroyTestResources) id(ws string) string {
	return strings.Join([]string{p.org, p.project, ws, "terraform"}, "/")
}

func (p *destroyTestResources) config(ws, settings string) func() string {
	return func() string {
		return fmt.Sprintf(`
resource "harness_platform_iacm_default_pipeline_destroy" "test" {
 org_id = %q
 project_id = %q
 workspace_id = %q
 provisioner_type = "terraform"
 pipeline_id = %q
 %s
}
`, p.org, p.project, ws, ws+"destroy", settings)
	}
}

const destroyDelaysHCL = `enable = true
 destroy_delay_value = 30
 destroy_delay_unit = "days"
 delete_workspace = true
 delete_delay_value = 2
 delete_delay_unit = "days"`

// Derive both dates from one UTC instant so a midnight rollover cannot change the interval.
func futureDestroyDates() (string, string) {
	now := time.Now().UTC()
	return now.AddDate(0, 0, 35).Format(time.DateOnly), now.AddDate(0, 0, 37).Format(time.DateOnly)
}

type expectedDestroySettings struct {
	enabled                  bool
	source, pipeline         string
	destroyDelay             int
	destroyUnit, destroyDate string
	deleteWorkspace          bool
	deleteDelay              int
	deleteUnit, deleteDate   string
}

func (want expectedDestroySettings) attributes(org, project, workspace string, dataSource bool) map[string]any {
	attrs := map[string]any{
		"org_id": org, "project_id": project, "workspace_id": workspace, "provisioner_type": "terraform",
		"pipeline_id": want.pipeline, "destroy_delay_value": want.destroyDelay, "destroy_delay_unit": want.destroyUnit,
		"destroy_on_date": want.destroyDate, "delete_workspace": want.deleteWorkspace,
		"delete_delay_value": want.deleteDelay, "delete_delay_unit": want.deleteUnit, "delete_on_date": want.deleteDate,
	}
	if dataSource {
		attrs["enabled"], attrs["source"] = want.enabled, want.source
	} else {
		attrs["enable"] = want.enabled
	}
	return attrs
}

func (p *destroyTestResources) checkState(address, ws string, want expectedDestroySettings) resource.TestCheckFunc {
	dataSource := address == "data."+destroyAddress
	checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(address, "id", p.id(ws))}
	for key, value := range want.attributes(p.org, p.project, ws, dataSource) {
		check := resource.TestCheckResourceAttr(address, key, fmt.Sprint(value))
		// Optional resource fields can be absent when Terraform represents an omitted value as null.
		if !dataSource && (value == "" || value == 0) {
			check = func(state *terraform.State) error {
				rs := state.RootModule().Resources[address]
				if rs == nil || rs.Primary == nil {
					return fmt.Errorf("missing state for %s", address)
				}
				if got, ok := rs.Primary.Attributes[key]; ok && got != fmt.Sprint(value) && got != "" {
					return fmt.Errorf("%s.%s still set to %q", address, key, got)
				}
				return nil
			}
		}
		checks = append(checks, check)
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func (want expectedDestroySettings) checkResponse(s nextgen.IacmWorkspaceDestroySettingsResponse) error {
	got := expectedDestroySettings{
		enabled: s.Enabled, source: s.Source, pipeline: s.PipelineId,
		destroyDelay: int(s.TTLValue), destroyUnit: s.TTLUnit, destroyDate: s.DestroyOnDate,
		deleteWorkspace: s.DeleteWorkspace, deleteDelay: int(s.DeleteDelayValue), deleteUnit: s.DeleteDelayUnit, deleteDate: s.DeleteOnDate,
	}
	if got != want {
		return fmt.Errorf("workspace destroy settings: got %+v, want %+v", got, want)
	}
	return nil
}

func (p *destroyTestResources) verify(ws string, want expectedDestroySettings) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(p.checkState(destroyAddress, ws, want), func(*terraform.State) error {
		c, ctx := acctest.TestAccGetPlatformClientWithContext()
		s, _, err := c.WorkspaceApi.GetIacmWorkspaceDestroySettings(ctx, c.AccountId, p.org, p.project, ws, "terraform")
		if err != nil {
			return err
		}
		if err := want.checkResponse(s); err != nil {
			return err
		}
		p.record("verified_enabled", "destroy_settings", ws)
		return nil
	})
}

func (p *destroyTestResources) verifyDisabled(_ *terraform.State) error {
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	s, _, err := c.WorkspaceApi.GetIacmWorkspaceDestroySettings(ctx, c.AccountId, p.org, p.project, p.first, "terraform")
	if err != nil {
		return err
	}
	disabled := expectedDestroySettings{source: "disabled"}
	if err := disabled.checkResponse(s); err != nil {
		return err
	}
	ws, _, err := c.WorkspaceApi.WorkspacesShowWorkspace(ctx, p.org, p.project, p.first, c.AccountId)
	if err != nil {
		return err
	}
	if ws.DefaultPipelines["destroy"].WorkspacePipeline != p.first+"destroy" {
		return fmt.Errorf("destroy assignment changed after schedule removal")
	}
	p.record("verified_disabled", "destroy_settings", p.first)
	return nil
}

func (p *destroyTestResources) resourceDefinitions() []contractv1.ContractDefinition {
	initial := p.config(p.first, destroyDelaysHCL)
	destroyDate, deleteDate := futureDestroyDates()
	datesHCL := fmt.Sprintf(`enable = true
 destroy_on_date = %q
 delete_workspace = true
 delete_on_date = %q`, destroyDate, deleteDate)
	created := p.verify(p.first, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.first + "destroy",
		destroyDelay: 30, destroyUnit: "days",
		deleteWorkspace: true, deleteDelay: 2, deleteUnit: "days",
	})
	dates := p.verify(p.first, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.first + "destroy",
		destroyDate:     destroyDate,
		deleteWorkspace: true, deleteDate: deleteDate,
	})
	retain := p.verify(p.second, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.second + "destroy",
		destroyDelay: 30, destroyUnit: "days",
	})
	return []contractv1.ContractDefinition{
		{
			TestName:           contractv1.TestCreateResource,
			Supported:          true,
			Description:        "Create a workspace override and verify both delays in Terraform and IaCM.",
			GetTerraformConfig: initial,
			Verifiers:          contractv1.VerifierDefinition{VerifyCreated: created},
		},
		{
			TestName:           contractv1.TestReadResource,
			Supported:          true,
			Description:        "Refresh the workspace override without changing either delay.",
			GetTerraformConfig: initial,
			Verifiers:          contractv1.VerifierDefinition{VerifyRead: created},
		},
		{
			TestName:                  contractv1.TestUpdateResource,
			Supported:                 true,
			Description:               "Replace both delays with fixed dates and retain the resource ID.",
			GetTerraformConfig:        initial,
			GetUpdatedTerraformConfig: p.config(p.first, datesHCL),
			Verifiers:                 contractv1.VerifierDefinition{VerifyUpdated: dates},
		},
		{
			TestName:           contractv1.TestDeleteResource,
			Supported:          true,
			Description:        "Disable the schedule and preserve the workspace destroy pipeline.",
			GetTerraformConfig: initial,
			Verifiers:          contractv1.VerifierDefinition{VerifyDeleted: p.verifyDisabled},
		},
		{
			TestName:                  contractv1.TestCreateUpdateDeleteResource,
			Supported:                 true,
			Description:               "Turn off automatic destruction and remove the disabled resource.",
			GetTerraformConfig:        initial,
			GetUpdatedTerraformConfig: p.config(p.first, "enable = false"),
			Verifiers: contractv1.VerifierDefinition{VerifyCreated: created,
				VerifyUpdated: resource.ComposeTestCheckFunc(p.checkState(destroyAddress, p.first, expectedDestroySettings{pipeline: p.first + "destroy"}), p.verifyDisabled),
				VerifyDeleted: p.verifyDisabled},
		},
		{
			TestName:           contractv1.TestImportResource,
			Supported:          true,
			Description:        "Import an enabled workspace override using the four-part ID.",
			GetTerraformConfig: initial,
			ResourceName:       destroyAddress,
			GetImportID:        func() string { return p.id(p.first) },
		},
		{
			TestName:           contractv1.TestIdempotencyResource,
			Supported:          true,
			Description:        "Plan the same destruction schedule twice without changes.",
			GetTerraformConfig: initial,
		},
		{
			TestName:           contractv1.TestExternalDeleteResource,
			Supported:          true,
			Description:        "Detect an out-of-band workspace opt-out.",
			GetTerraformConfig: initial,
			ExternalAction:     func() error { return p.disable(p.first) },
		},
		{
			TestName:           contractv1.TestExternalUpdateResource,
			Supported:          true,
			Description:        "Detect an out-of-band change to the destruction delay.",
			GetTerraformConfig: initial,
			ExternalAction: func() error {
				return p.schedule(p.first, nextgen.IacmWorkspaceDestroySettingsRequest{DestroyDelayValue: 45, DestroyDelayUnit: "days"})
			},
		},
		{
			TestName:           contractv1.TestForceNewResource,
			Supported:          true,
			Description:        "Move to another workspace and verify the original schedule is disabled.",
			GetTerraformConfig: initial,
			GetUpdatedTerraformConfig: p.config(p.second, `enable = true
 destroy_delay_value = 30
 destroy_delay_unit = "days"
 delete_workspace = false`),
			Verifiers: contractv1.VerifierDefinition{VerifyUpdated: resource.ComposeTestCheckFunc(p.verifyDisabled, retain)},
		},
		{
			TestName:           contractv1.TestInvalidConfigurationResource,
			Supported:          true,
			Description:        "Reject a destruction date combined with a delay.",
			GetTerraformConfig: p.config(p.first, destroyDelaysHCL+fmt.Sprintf("\n destroy_on_date = %q", destroyDate)),
			ExpectError:        regexp.MustCompile("set either destroy_delay_value"),
		},
		{
			TestName:           contractv1.TestImportNonExistentResource,
			Supported:          true,
			Description:        "Reject a valid import ID for a missing workspace.",
			GetTerraformConfig: initial,
			ResourceName:       destroyAddress,
			GetImportID:        func() string { return p.id(p.repo + "missing") },
			ExpectError:        regexp.MustCompile("(?i)cannot import|non-existent remote object|not found|no resource"),
		},
		{
			TestName:          contractv1.TestAPIErrorResource,
			UnsupportedReason: "HTTP failures are injected by the offline tests.",
		},
		{
			TestName:          contractv1.TestAsyncResource,
			UnsupportedReason: "Workspace settings are synchronous.",
		},
		{
			TestName:          contractv1.TestTimeoutResource,
			UnsupportedReason: "Poll deadlines are covered by resourcebuilder/v1.",
		},
	}
}

func TestAccResourceIacmDefaultPipelineDestroyWorkspace(t *testing.T) {
	p := newDestroyTestResources()
	c := contractv1.ResourceAccTestContractV1{
		GetSerializerKey: p.serializerKey,
		GetRequiredEnv:   p.requiredEnv,
		TestCase:         p.testCase,
		PreRun:           p.setup,
		Definitions:      p.resourceDefinitions(),
		DebugSettings:    destroyDebug(),
	}
	c.Run(t)
}

// Unit tests use a mock HTTP transport and require no credentials.

const (
	destroyPath        = "/iacm/api/orgs/org/projects/proj/workspaces/ws/ephemeral-config"
	destroyListPath    = "/iacm/api/orgs/org/projects/proj/settings/default-pipelines?workspace=ws"
	destroyReadPath    = destroyPath + "?provisioner=terraform"
	destroyID          = "org/proj/ws/terraform"
	destroyAssignments = `[{"operation":"destroy","provisioner":"terraform","pipeline":"project"},{"operation":"destroy","provisioner":"terraform","workspace":"ws","pipeline":"cleanup"}]`
	destroyDisabled    = `{"enabled":false,"source":"disabled"}`
)

type destroyTransport func(*http.Request) (*http.Response, error)

func (f destroyTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type destroyExchange struct {
	method, path, body string
	status             int
	response           string
}

func destroySession(t *testing.T, steps ...destroyExchange) *internal.Session {
	t.Helper()
	cfg := nextgen.NewConfiguration()
	cfg.AccountId, cfg.ApiKey, cfg.BasePath = "account", "test-key", "https://example.invalid"
	cfg.HTTPClient.RetryMax = 0
	cfg.HTTPClient.HTTPClient.Transport = destroyTransport(func(req *http.Request) (*http.Response, error) {
		require.NotEmpty(t, steps, "unexpected %s %s", req.Method, req.URL)
		step := steps[0]
		steps = steps[1:]
		require.Equal(t, step.method, req.Method)
		require.Equal(t, step.path, req.URL.RequestURI())
		if step.body != "" {
			require.NotNil(t, req.Body)
			defer req.Body.Close()
			b, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.JSONEq(t, step.body, string(b))
		}
		return &http.Response{Request: req, StatusCode: step.status, Status: http.StatusText(step.status), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(step.response))}, nil
	})
	t.Cleanup(func() { require.Empty(t, steps, "missing HTTP calls") })
	return &internal.Session{PLClient: nextgen.NewAPIClient(cfg)}
}

func destroyData(t *testing.T, r *schema.Resource, settings map[string]interface{}) *schema.ResourceData {
	t.Helper()
	values := map[string]interface{}{"org_id": "org", "project_id": "proj", "workspace_id": "ws", "provisioner_type": "terraform"}
	for k, v := range settings {
		values[k] = v
	}
	return schema.TestResourceDataRaw(t, r.Schema, values)
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceValidation(t *testing.T) {
	destroyDate, deleteDate := futureDestroyDates()
	past := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	invalid := destroyDate[:4] + "-02-30"
	type fields = map[string]interface{}
	for _, tc := range []struct {
		name   string
		values fields
		want   string
	}{
		{"disabled", fields{"enable": false}, ""},
		{"retain", fields{"destroy_delay_value": 7, "destroy_delay_unit": "days"}, ""},
		{"dates", fields{"destroy_on_date": destroyDate, "delete_workspace": true, "delete_on_date": deleteDate}, ""},
		{"missing pipeline", fields{"pipeline_id": ""}, "pipeline_id"},
		{"missing schedule", fields{}, "destroy_delay_value"},
		{"missing unit", fields{"destroy_delay_value": 7}, "destroy_delay_unit"},
		{"missing value", fields{"destroy_delay_unit": "hours"}, "destroy_delay_value"},
		{"conflict", fields{"destroy_delay_value": 7, "destroy_delay_unit": "days", "destroy_on_date": destroyDate}, "either"},
		{"invalid date", fields{"destroy_on_date": invalid}, "YYYY-MM-DD"},
		{"past", fields{"destroy_on_date": past}, "today"},
		{"past delete", fields{"destroy_delay_value": 7, "destroy_delay_unit": "days", "delete_workspace": true, "delete_on_date": past}, "delete_on_date must be today"},
		{"invalid delete", fields{"destroy_on_date": destroyDate, "delete_workspace": true, "delete_on_date": invalid}, "YYYY-MM-DD"},
		{"same day", fields{"destroy_on_date": destroyDate, "delete_workspace": true, "delete_on_date": destroyDate}, "after"},
		{"missing delete", fields{"destroy_on_date": destroyDate, "delete_workspace": true}, "delete_delay_value"},
		{"unexpected delete", fields{"destroy_on_date": destroyDate, "delete_delay_unit": "hours"}, "delete_workspace"},
		{"early delete", fields{"destroy_on_date": deleteDate, "delete_workspace": true, "delete_on_date": destroyDate}, "after"},
		{"delete conflict", fields{"destroy_on_date": destroyDate, "delete_workspace": true, "delete_on_date": deleteDate, "delete_delay_value": 2, "delete_delay_unit": "days"}, "either"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := fields{"org_id": "org", "project_id": "proj", "workspace_id": "ws", "provisioner_type": "terraform", "enable": true, "pipeline_id": "cleanup"}
			for k, v := range tc.values {
				values[k] = v
			}
			r := iacm.ResourceIacmDefaultPipelineDestroy()
			_, err := r.Diff(t.Context(), nil, terraform.NewResourceConfigRaw(values), nil)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceExpiredDates(t *testing.T) {
	now := time.Now().UTC()
	date := func(days int) string { return now.AddDate(0, 0, days).Format(time.DateOnly) }
	type fields = map[string]any
	for _, tc := range []struct {
		name           string
		prior, changes fields
		wantError      string
	}{
		{"unchanged expired dates", nil, nil, ""},
		{"unchanged expired destruction with pending deletion", fields{"delete_on_date": date(5)}, nil, ""},
		{"change only deletion to future", nil, fields{"delete_on_date": date(5)}, ""},
		{"change both to future", nil, fields{"destroy_on_date": date(5), "delete_on_date": date(7)}, ""},
		{"disable expired schedule", nil, fields{"enable": false}, ""},
		{"enable expired schedule", fields{"enable": false}, fields{"enable": true}, "destroy_on_date must be today"},
		{"change destruction to past", nil, fields{"destroy_on_date": date(-5)}, "destroy_on_date must be today"},
		{"change deletion to past", nil, fields{"delete_on_date": date(-1)}, "delete_on_date must be today"},
		{"unchanged malformed date", fields{"destroy_on_date": "invalid"}, nil, "YYYY-MM-DD"},
		{"unchanged reversed dates", fields{"delete_on_date": date(-6)}, nil, "delete_on_date must be after"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := iacm.ResourceIacmDefaultPipelineDestroy()
			values := fields{
				"org_id": "org", "project_id": "proj", "workspace_id": "ws", "provisioner_type": "terraform",
				"pipeline_id": "cleanup", "enable": true, "destroy_on_date": date(-4),
				"delete_workspace": true, "delete_on_date": date(-2),
			}
			for k, v := range tc.prior {
				values[k] = v
			}
			previous := schema.TestResourceDataRaw(t, r.Schema, values)
			previous.SetId(destroyID)
			state := previous.State()
			require.NotNil(t, state)
			for k, v := range tc.changes {
				values[k] = v
			}
			diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(values), nil)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, len(tc.changes) == 0, diff == nil || diff.Empty(), "unexpected Terraform plan")
		})
	}
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceLifecycle(t *testing.T) {
	destroyDate, deleteDate := futureDestroyDates()
	session := destroySession(t,
		destroyExchange{"GET", destroyListPath, "", 200, destroyAssignments},
		destroyExchange{"PUT", destroyPath, `{"pipeline_id":"cleanup","provisioner":"terraform","destroy_delay_value":7,"destroy_delay_unit":"days","delete_workspace":true,"delete_delay_value":2,"delete_delay_unit":"hours"}`, 204, ""},
		destroyExchange{"GET", destroyReadPath, "", 200, `{"enabled":true,"source":"workspace","pipeline_id":"cleanup","ttl_value":7,"ttl_unit":"days","delete_workspace":true,"delete_delay_value":2,"delete_delay_unit":"hours"}`},
		destroyExchange{"GET", destroyListPath, "", 200, destroyAssignments},
		destroyExchange{"PUT", destroyPath, fmt.Sprintf(`{"pipeline_id":"cleanup","provisioner":"terraform","destroy_on_date":%q,"delete_workspace":true,"delete_on_date":%q}`, destroyDate, deleteDate), 200, "  "},
		destroyExchange{"GET", destroyReadPath, "", 200, fmt.Sprintf(`{"enabled":true,"source":"workspace","pipeline_id":"cleanup","destroy_on_date":%q,"delete_workspace":true,"delete_on_date":%q}`, destroyDate, deleteDate)},
		destroyExchange{"GET", destroyListPath, "", 200, destroyAssignments},
		destroyExchange{"PUT", destroyPath, fmt.Sprintf(`{"pipeline_id":"cleanup","provisioner":"terraform","destroy_on_date":%q,"delete_workspace":false}`, destroyDate), 204, ""},
		destroyExchange{"GET", destroyReadPath, "", 200, fmt.Sprintf(`{"enabled":true,"source":"workspace","pipeline_id":"cleanup","destroy_on_date":%q}`, destroyDate)},
		destroyExchange{"DELETE", destroyReadPath, "", 204, ""},
		destroyExchange{"GET", destroyReadPath, "", 200, destroyDisabled},
	)
	r := iacm.ResourceIacmDefaultPipelineDestroy()
	d := destroyData(t, r, map[string]interface{}{"enable": true, "pipeline_id": "cleanup", "destroy_delay_value": 7, "destroy_delay_unit": "days", "delete_workspace": true, "delete_delay_value": 2, "delete_delay_unit": "hours"})
	require.Empty(t, r.CreateContext(t.Context(), d, session))
	requireDestroyState(t, d, false, expectedDestroySettings{
		enabled: true, pipeline: "cleanup",
		destroyDelay: 7, destroyUnit: "days",
		deleteWorkspace: true, deleteDelay: 2, deleteUnit: "hours",
	})
	for k, v := range map[string]any{"destroy_delay_value": 0, "destroy_delay_unit": "", "delete_delay_value": 0, "delete_delay_unit": "", "destroy_on_date": destroyDate, "delete_on_date": deleteDate} {
		require.NoError(t, d.Set(k, v))
	}
	require.Empty(t, r.UpdateContext(t.Context(), d, session))
	requireDestroyState(t, d, false, expectedDestroySettings{
		enabled: true, pipeline: "cleanup",
		destroyDate:     destroyDate,
		deleteWorkspace: true, deleteDate: deleteDate,
	})
	require.NoError(t, d.Set("delete_workspace", false))
	require.NoError(t, d.Set("delete_on_date", ""))
	require.Empty(t, r.UpdateContext(t.Context(), d, session))
	requireDestroyState(t, d, false, expectedDestroySettings{enabled: true, pipeline: "cleanup", destroyDate: destroyDate})
	require.Empty(t, r.DeleteContext(t.Context(), d, session))
	require.Empty(t, d.Id())
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceDisable(t *testing.T) {
	r := iacm.ResourceIacmDefaultPipelineDestroy()
	d := destroyData(t, r, map[string]interface{}{"enable": false, "pipeline_id": "cleanup", "destroy_delay_value": 7, "destroy_delay_unit": "days"})
	session := destroySession(t, destroyExchange{"DELETE", destroyReadPath, "", 200, "{}"}, destroyExchange{"GET", destroyReadPath, "", 200, destroyDisabled})
	require.Empty(t, r.CreateContext(t.Context(), d, session))
	requireDestroyState(t, d, false, expectedDestroySettings{pipeline: "cleanup", destroyDelay: 7, destroyUnit: "days"})
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceAssignment(t *testing.T) {
	r := iacm.ResourceIacmDefaultPipelineDestroy()
	for _, tc := range []struct{ name, rows, want string }{
		{"missing", "[]", "no destroy pipeline"},
		{"wrong scope", `[{"operation":"plan","provisioner":"terraform","pipeline":"project"},{"operation":"destroy","provisioner":"terraform","workspace":"other","pipeline":"project"}]`, "no destroy pipeline"},
		{"workspace takes precedence", destroyAssignments, "pipeline_id must match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := destroyData(t, r, map[string]interface{}{"enable": true, "pipeline_id": "project", "destroy_delay_value": 1, "destroy_delay_unit": "days"})
			diags := r.CreateContext(t.Context(), d, destroySession(t, destroyExchange{"GET", destroyListPath, "", 200, tc.rows}))
			require.True(t, diags.HasError())
			require.Contains(t, diags[0].Summary, tc.want)
			require.Empty(t, d.Id())
		})
	}
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceSinglePoll(t *testing.T) {
	r := iacm.ResourceIacmDefaultPipelineDestroy()
	d := destroyData(t, r, map[string]interface{}{"enable": true, "pipeline_id": "project", "destroy_delay_value": 7, "destroy_delay_unit": "days"})
	session := destroySession(t,
		destroyExchange{"GET", destroyListPath, "", 200, `[{"provisioner":"terraform","operation":"destroy","pipeline":"project"}]`},
		destroyExchange{"PUT", destroyPath, `{"pipeline_id":"project","provisioner":"terraform","destroy_delay_value":7,"destroy_delay_unit":"days","delete_workspace":false}`, 204, ""},
		destroyExchange{"GET", destroyReadPath, "", 200, `{"source":"workspace","enabled":true,"ttl_value":5,"ttl_unit":"days"}`})
	diags := r.CreateContext(t.Context(), d, session)
	require.True(t, diags.HasError())
	require.Contains(t, diags[0].Summary, "did not converge")
	require.Equal(t, destroyID, d.Id())
}

func requireDestroyState(t *testing.T, d *schema.ResourceData, dataSource bool, want expectedDestroySettings) {
	t.Helper()
	require.Equal(t, destroyID, d.Id())
	for key, value := range want.attributes("org", "proj", "ws", dataSource) {
		require.Equal(t, value, d.Get(key), key)
	}
}

type destroyReadCase struct {
	name   string
	status int
	body   string
	want   expectedDestroySettings
}

func destroyReadCases() []destroyReadCase {
	destroyDate, deleteDate := futureDestroyDates()
	return []destroyReadCase{
		{"workspace delays", 200, `{"source":"workspace","enabled":true,"pipeline_id":"cleanup","ttl_value":30,"ttl_unit":"days","delete_workspace":true,"delete_delay_value":2,"delete_delay_unit":"hours"}`,
			expectedDestroySettings{
				enabled: true, source: "workspace", pipeline: "cleanup",
				destroyDelay: 30, destroyUnit: "days",
				deleteWorkspace: true, deleteDelay: 2, deleteUnit: "hours",
			}},
		{"workspace dates", 200, fmt.Sprintf(`{"source":"workspace","enabled":true,"pipeline_id":"cleanup","destroy_on_date":%q,"delete_workspace":true,"delete_on_date":%q}`, destroyDate, deleteDate),
			expectedDestroySettings{
				enabled: true, source: "workspace", pipeline: "cleanup",
				destroyDate:     destroyDate,
				deleteWorkspace: true, deleteDate: deleteDate,
			}},
		{"retain workspace", 200, `{"source":"workspace","enabled":true,"pipeline_id":"cleanup","ttl_value":40,"ttl_unit":"days","delete_workspace":false}`,
			expectedDestroySettings{
				enabled: true, source: "workspace", pipeline: "cleanup",
				destroyDelay: 40, destroyUnit: "days",
			}},
		{"inherited", 200, `{"source":"project","enabled":true,"pipeline_id":"project","ttl_value":5,"ttl_unit":"days","delete_workspace":true,"delete_delay_value":6,"delete_delay_unit":"hours"}`,
			expectedDestroySettings{
				enabled: true, source: "project", pipeline: "project",
				destroyDelay: 5, destroyUnit: "days",
				deleteWorkspace: true, deleteDelay: 6, deleteUnit: "hours",
			}},
		{"opt-out", 200, destroyDisabled, expectedDestroySettings{source: "disabled"}},
		{"unset", 200, `{"enabled":false}`, expectedDestroySettings{}},
		{"missing workspace", 404, `{"message":"not found"}`, expectedDestroySettings{}},
		{"forbidden", 403, `{"message":"denied"}`, expectedDestroySettings{}},
	}
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceRead(t *testing.T) {
	for _, tc := range destroyReadCases() {
		t.Run(tc.name, func(t *testing.T) {
			read := destroyExchange{"GET", destroyReadPath, "", tc.status, tc.body}
			session := destroySession(t, read)
			r := iacm.ResourceIacmDefaultPipelineDestroy()
			settings := map[string]interface{}{"enable": true}
			if tc.want.source == "disabled" {
				// An external disable clears the active schedule while keeping the assignment.
				settings["pipeline_id"] = "cleanup"
				settings["destroy_delay_value"], settings["destroy_delay_unit"] = 30, "days"
				settings["delete_workspace"] = true
				settings["delete_delay_value"], settings["delete_delay_unit"] = 2, "days"
				tc.want.pipeline = "cleanup"
			}
			d := destroyData(t, r, settings)
			d.SetId(destroyID)
			diags := r.ReadContext(t.Context(), d, session)
			require.Equal(t, tc.status == 403, diags.HasError())
			switch tc.want.source {
			case "workspace", "disabled":
				requireDestroyState(t, d, false, tc.want)
			default:
				require.Equal(t, tc.status == 403, d.Id() != "")
			}
		})
	}
}

func TestUnitResourceIacmDefaultPipelineDestroyWorkspaceImport(t *testing.T) {
	r := iacm.ResourceIacmDefaultPipelineDestroy()
	for _, id := range []string{destroyID, "org/proj/terraform", "org/proj//terraform"} {
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
		d.SetId(id)
		states, err := r.Importer.StateContext(t.Context(), d, nil)
		if id != destroyID {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Len(t, states, 1)
		require.Equal(t, destroyID, states[0].Id())
		require.Equal(t, "org", states[0].Get("org_id"))
		require.Equal(t, "proj", states[0].Get("project_id"))
		require.Equal(t, "ws", states[0].Get("workspace_id"))
		require.Equal(t, "terraform", states[0].Get("provisioner_type"))
	}
}
