/*
IaCM Workspace Destroy Settings — Terraform Data Source Tests (TestAccDataSourceIacmDefaultPipelineDestroyWorkspace)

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

# Run all 7 supported acceptance cases from the terraform-provider-harness root:

	unset SINGLE_TEST
	go test ./internal/service/platform/iacm \
	  -run '^TestAccDataSourceIacmDefaultPipelineDestroyWorkspace$' -v -count=1 -timeout=30m

# Run one acceptance case locally:

	SINGLE_TEST=RefreshDataSourceTest go test ./internal/service/platform/iacm \
	  -run '^TestAccDataSourceIacmDefaultPipelineDestroyWorkspace$' -v -count=1 -timeout=10m

# Run all unit tests without Harness credentials:

	go test ./internal/service/platform/iacm \
	  -run '^TestUnitDataSourceIacmDefaultPipelineDestroyWorkspace' -v -count=1

# Test execution order:

	Missing required variables or opt-in flags cause the suite to skip before setup.
	Use a dedicated project with Harness Code and IaCM enabled. Even for one case,
	destroyTestResources.setup in resource_iacm_default_pipeline_destroy_test.go creates
	one private repository and two Terraform workspaces (a and b) through the SDK.
	Each suite owns its resources. The workspaces use placeholder destroy pipeline
	IDs. No test creates or runs a pipeline.
	The cases run in the order below. Before each successful initial lookup,
	the SDK sets a 30-day TTL on workspace a with deletion two days after destruction.
	Terraform reads the settings and checks the resulting state.
	Cleanup disables schedules, deletes the workspaces and removes the repository.
	Check the journal for hsf181tf identifiers if the run is interrupted.

Acceptance tests:

	ReadDataSourceTest
	  Verify all four inputs and all eleven read-only attributes, including
	  the assigned pipeline, both delays and empty date fields.
	RefreshDataSourceTest
	  Set destroy and deletion dates 35 and 37 days from today in UTC.
	  Refresh must show both dates and clear both delays and their units.
	NonExistentDataSourceTest
	  Look up a missing workspace. Expect a workspace not found error.
	InvalidConfigurationDataSourceTest
	  Omit workspace_id. Expect Terraform to report the missing required argument.
	ExternalUpdateDataSourceTest
	  Disable the schedule through the SDK. Expect enabled=false, source=disabled
	  and cleared pipeline and schedule fields.
	ChangedInputDataSourceTest
	  Set a 60-day TTL on workspace b. Switch the lookup from a to b and verify
	  the new workspace ID, pipeline, delay and delete_workspace=false.
	IdempotencyDataSourceTest
	  Repeat the lookup. Expect the same values and an empty plan.

Unit tests (in-memory HTTP transport):

	TestUnitDataSourceIacmDefaultPipelineDestroyWorkspaceRead
	  Check workspace, inherited, disabled and unset settings. Verify that
	  HTTP 404 and 403 responses produce errors.
	TestUnitDataSourceIacmDefaultPipelineDestroyWorkspaceRefresh
	  Reuse Terraform state across successive reads and check every field
	  after changing schedule types, retaining the workspace and opting out.
*/
package iacm_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/iacm"
	"github.com/stretchr/testify/require"
)

// Acceptance tests

func (p *destroyTestResources) lookupConfig(ws string) func() string {
	return func() string {
		selector := ""
		if ws != "" {
			selector = fmt.Sprintf("workspace_id = %q", ws)
		}
		return fmt.Sprintf(`
data "harness_platform_iacm_default_pipeline_destroy" "test" {
 org_id = %q
 project_id = %q
 %s
 provisioner_type = "terraform"
}
`, p.org, p.project, selector)
	}
}

func (p *destroyTestResources) dataSourceDefinitions() []contractv1.DataSourceContractDefinition {
	const address = "data." + destroyAddress
	read := p.lookupConfig(p.first)
	destroyDate, deleteDate := futureDestroyDates()
	seed := func() error {
		return p.schedule(p.first, nextgen.IacmWorkspaceDestroySettingsRequest{
			DestroyDelayValue: 30, DestroyDelayUnit: "days", DeleteWorkspace: true, DeleteDelayValue: 2, DeleteDelayUnit: "days",
		})
	}
	check := p.checkState(address, p.first, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.first + "destroy",
		destroyDelay: 30, destroyUnit: "days",
		deleteWorkspace: true, deleteDelay: 2, deleteUnit: "days",
	})
	dates := p.checkState(address, p.first, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.first + "destroy",
		destroyDate:     destroyDate,
		deleteWorkspace: true, deleteDate: deleteDate,
	})
	disabled := p.checkState(address, p.first, expectedDestroySettings{source: "disabled"})
	retain := p.checkState(address, p.second, expectedDestroySettings{
		enabled: true, source: "workspace", pipeline: p.second + "destroy",
		destroyDelay: 60, destroyUnit: "days",
	})
	return []contractv1.DataSourceContractDefinition{
		{
			TestName:           contractv1.TestReadDataSource,
			Supported:          true,
			Description:        "Read the workspace delay and effective pipeline.",
			PreTest:            seed,
			GetTerraformConfig: read,
			Verifiers:          contractv1.DataSourceVerifierDefinition{VerifyRead: check},
		},
		{
			TestName:           contractv1.TestRefreshDataSource,
			Supported:          true,
			Description:        "Refresh after replacing both delays with future dates.",
			PreTest:            seed,
			GetTerraformConfig: read,
			ExternalAction: func() error {
				return p.schedule(p.first, nextgen.IacmWorkspaceDestroySettingsRequest{DestroyOnDate: destroyDate, DeleteWorkspace: true, DeleteOnDate: deleteDate})
			},
			Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: check,
				VerifyRefreshed: dates},
		},
		{
			TestName:           contractv1.TestNonExistentDataSource,
			Supported:          true,
			Description:        "Report a missing workspace.",
			GetTerraformConfig: p.lookupConfig(p.repo + "missing"),
			ExpectError:        regexp.MustCompile("(?is)workspace .*not found"),
		},
		{
			TestName:           contractv1.TestInvalidConfigurationDataSource,
			Supported:          true,
			Description:        "Reject a missing workspace identifier.",
			GetTerraformConfig: p.lookupConfig(""),
			ExpectError:        regexp.MustCompile(`The argument "workspace_id" is required`),
		},
		{
			TestName:           contractv1.TestExternalUpdateDataSource,
			Supported:          true,
			Description:        "Read a workspace opt-out and clear the old delay.",
			PreTest:            seed,
			GetTerraformConfig: read,
			ExternalAction:     func() error { return p.disable(p.first) },
			Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: check,
				VerifyExternalUpdate: disabled},
		},
		{
			TestName:    contractv1.TestChangedInputDataSource,
			Supported:   true,
			Description: "Switch the lookup to a second workspace with a different delay.",
			PreTest: func() error {
				if err := seed(); err != nil {
					return err
				}
				return p.schedule(p.second, nextgen.IacmWorkspaceDestroySettingsRequest{DestroyDelayValue: 60, DestroyDelayUnit: "days"})
			},
			GetTerraformConfig:        read,
			GetUpdatedTerraformConfig: p.lookupConfig(p.second),
			Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: check,
				VerifyChangedInput: retain},
		},
		{
			TestName:           contractv1.TestIdempotencyDataSource,
			Supported:          true,
			Description:        "Repeat the lookup and verify an empty plan.",
			PreTest:            seed,
			GetTerraformConfig: read,
			Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: check,
				VerifyIdempotency: check},
		},
	}
}

func TestAccDataSourceIacmDefaultPipelineDestroyWorkspace(t *testing.T) {
	p := newDestroyTestResources()
	c := contractv1.DataSourceAccTestContractV1{
		GetSerializerKey: p.serializerKey,
		GetRequiredEnv:   p.requiredEnv,
		TestCase:         p.testCase,
		PreRun:           p.setup,
		Definitions:      p.dataSourceDefinitions(),
		DebugSettings:    destroyDebug(),
	}
	c.Run(t)
}

// Unit tests for effective workspace settings and lookup failures.

func TestUnitDataSourceIacmDefaultPipelineDestroyWorkspaceRead(t *testing.T) {
	for _, tc := range destroyReadCases() {
		t.Run(tc.name, func(t *testing.T) {
			read := destroyExchange{"GET", destroyReadPath, "", tc.status, tc.body}
			session := destroySession(t, read)
			ds := iacm.DataSourceIacmDefaultPipelineDestroy()
			lookup := destroyData(t, ds, nil)
			diags := ds.ReadContext(t.Context(), lookup, session)
			require.Equal(t, tc.status >= 400, diags.HasError())
			if tc.status == 200 {
				requireDestroyState(t, lookup, true, tc.want)
			}
		})
	}
}

func TestUnitDataSourceIacmDefaultPipelineDestroyWorkspaceRefresh(t *testing.T) {
	ds := iacm.DataSourceIacmDefaultPipelineDestroy()
	lookup := destroyData(t, ds, nil)
	// Keep one ResourceData across reads to catch stale fields after the API omits them.
	for _, tc := range destroyReadCases() {
		if tc.status != 200 {
			continue
		}
		session := destroySession(t, destroyExchange{"GET", destroyReadPath, "", tc.status, tc.body})
		diags := ds.ReadContext(t.Context(), lookup, session)
		require.False(t, diags.HasError(), "%s: %v", tc.name, diags)
		requireDestroyState(t, lookup, true, tc.want)
	}
}
