package iacm_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const workspaceDriftConfigDataSourceAddress = "data.harness_platform_iacm_workspace_drift_config.test"

var workspaceDriftConfigDataSourceDefinitions = func(p workspaceDriftConfigTests) []contractv1.DataSourceContractDefinition {
	return []contractv1.DataSourceContractDefinition{
		{
			TestName:    contractv1.TestReadDataSource,
			Supported:   true,
			Description: "Reads an existing workspace drift config and verifies all attributes are populated in Terraform state.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			PreTest:            p.prepareDataSourceFixture,
			PostTest:           p.cleanupDataSourceFixture,
			GetTerraformConfig: p.getDataSourceOnlyTfConfig,
			Verifiers:          contractv1.DataSourceVerifierDefinition{VerifyRead: p.verifyDataSourceRead},
		},
		{
			TestName:       contractv1.TestRefreshDataSource,
			ExternalAction: p.updateDataSourceFixture,
			Supported:      true,
			Description:    "Refreshes state after an external change and verifies updated values.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			PreTest:            p.prepareDataSourceFixture,
			PostTest:           p.cleanupDataSourceFixture,
			GetTerraformConfig: p.getDataSourceOnlyTfConfig,
			Verifiers: contractv1.DataSourceVerifierDefinition{
				VerifyRead:      p.verifyDataSourceRead,
				VerifyRefreshed: p.verifyDataSourceRefreshed,
			},
		},
		{
			TestName:    contractv1.TestNonExistentDataSource,
			Supported:   true,
			Description: "Attempts to read a data source for a nonexistent workspace and verifies an error is returned.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			GetTerraformConfig: p.getNonExistentDataSourceConfig,
			ExpectError:        regexp.MustCompile(`(?i)workspace drift config not found`),
		},
		{
			TestName:    contractv1.TestInvalidConfigurationDataSource,
			Supported:   true,
			Description: "Omits a required attribute and verifies Terraform returns a configuration error.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			GetTerraformConfig: p.getInvalidDataSourceConfig,
			ExpectError:        regexp.MustCompile(`The argument "workspace_id" is required`),
		},
		{
			TestName:    contractv1.TestExternalUpdateDataSource,
			Supported:   true,
			Description: "Changes run_every via API outside Terraform and verifies a subsequent normal apply reflects the update.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			PreTest:            p.prepareDataSourceFixture,
			PostTest:           p.cleanupDataSourceFixture,
			GetTerraformConfig: p.getDataSourceOnlyTfConfig,
			ExternalAction:     p.updateDataSourceFixture,
			Verifiers: contractv1.DataSourceVerifierDefinition{
				VerifyRead:           p.verifyDataSourceRead,
				VerifyExternalUpdate: p.verifyDataSourceExternalUpdate,
			},
		},
		{
			TestName:    contractv1.TestChangedInputDataSource,
			Supported:   true,
			Description: "Switches workspace_id from workspace to workspace2 and verifies the data source reads the second workspace's config.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			PreTest:                   p.prepareChangedInputFixtures,
			PostTest:                  p.cleanupChangedInputFixtures,
			GetTerraformConfig:        p.getDataSourceOnlyTfConfig,
			GetUpdatedTerraformConfig: p.getDataSourceOnlyTfConfigWorkspace2,
			Verifiers: contractv1.DataSourceVerifierDefinition{
				VerifyRead:         p.verifyDataSourceRead,
				VerifyChangedInput: p.verifyDataSourceChangedInput,
			},
		},
		{
			TestName:    contractv1.TestIdempotencyDataSource,
			Supported:   true,
			Description: "Verifies repeated reads with identical HCL produce equivalent Terraform state and no unexpected plan changes.",

			PreTestDelay:  500 * time.Millisecond,
			PostTestDelay: 500 * time.Millisecond,

			PreTest:            p.prepareDataSourceFixture,
			PostTest:           p.cleanupDataSourceFixture,
			GetTerraformConfig: p.getDataSourceOnlyTfConfig,
			Verifiers:          p.getDataSourceIdempotencyVerifiers(),
		},
	}
}

func (p workspaceDriftConfigTests) getDataSourceOnlyTfConfigWorkspace2() string {
	return fmt.Sprintf(`
data "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = %q
  project_id       = %q
  workspace_id     = %q
  provisioner_type = "opentofu"
}`, p.org, p.project, p.workspace2)
}

func (p workspaceDriftConfigTests) getDataSourceTfConfig() string {
	return fmt.Sprintf(`
resource "harness_platform_iacm_workspace_drift_config" "prereq" {
  org_id           = %q
  project_id       = %q
  workspace_id     = %q
  provisioner_type = "opentofu"
  pipeline_id      = %q
  run_every        = %d
  run_every_unit   = %q
}

data "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = harness_platform_iacm_workspace_drift_config.prereq.org_id
  project_id       = harness_platform_iacm_workspace_drift_config.prereq.project_id
  workspace_id     = harness_platform_iacm_workspace_drift_config.prereq.workspace_id
  provisioner_type = harness_platform_iacm_workspace_drift_config.prereq.provisioner_type
}`, p.org, p.project, p.workspace, p.pipeline, p.runEvery, p.runEveryUnit)
}

func (p workspaceDriftConfigTests) getDataSourceOnlyTfConfig() string {
	return fmt.Sprintf(`
data "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = %q
  project_id       = %q
  workspace_id     = %q
  provisioner_type = "opentofu"
}`, p.org, p.project, p.workspace)
}

func (p workspaceDriftConfigTests) getNonExistentDataSourceConfig() string {
	return fmt.Sprintf(`
data "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = %q
  project_id       = %q
  workspace_id     = "nonexistent-workspace-iacm"
  provisioner_type = "opentofu"
}`, p.org, p.project)
}

func (p workspaceDriftConfigTests) getInvalidDataSourceConfig() string {
	return fmt.Sprintf(`
data "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = %q
  project_id       = %q
  provisioner_type = "opentofu"
}`, p.org, p.project)
}

func (p workspaceDriftConfigTests) verifyDataSourceRead(s *terraform.State) error {
	return p.verifyDataSourceState(s, p.runEvery)
}
func (p workspaceDriftConfigTests) verifyDataSourceRefreshed(s *terraform.State) error {
	return p.verifyDataSourceState(s, p.updatedRunEvery)
}
func (p workspaceDriftConfigTests) verifyDataSourceExternalUpdate(s *terraform.State) error {
	return p.verifyDataSourceState(s, p.updatedRunEvery)
}
func (p workspaceDriftConfigTests) verifyDataSourceState(s *terraform.State, expected int32) error {
	client, ctx := acctest.TestAccGetPlatformClientWithContext()
	got, resp, err := client.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(ctx, client.AccountId, p.org, p.project, p.workspace, "opentofu")
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("verify data source: GET: %w", err)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		return fmt.Errorf("verify data source: unexpected GET response: %v", resp)
	}
	if !got.Enabled || got.PipelineId != p.pipeline || got.RunEvery != expected || got.RunEveryUnit != p.runEveryUnit || got.TriggerId == "" {
		return fmt.Errorf("unexpected remote drift configuration: enabled=%v pipeline=%q every=%d unit=%q trigger=%q", got.Enabled, got.PipelineId, got.RunEvery, got.RunEveryUnit, got.TriggerId)
	}
	checks := []struct{ name, value string }{
		{"id", fmt.Sprintf("%s/%s/%s/opentofu", p.org, p.project, p.workspace)},
		{"org_id", p.org}, {"project_id", p.project}, {"workspace_id", p.workspace}, {"provisioner_type", "opentofu"},
		{"pipeline_id", p.pipeline}, {"run_every", fmt.Sprint(expected)}, {"run_every_unit", p.runEveryUnit}, {"enabled", "true"}, {"trigger_id", got.TriggerId},
	}
	for _, check := range checks {
		if err := resource.TestCheckResourceAttr(workspaceDriftConfigDataSourceAddress, check.name, check.value)(s); err != nil {
			return err
		}
	}
	return nil
}

func (p workspaceDriftConfigTests) getDataSourceIdempotencyVerifiers() contractv1.DataSourceVerifierDefinition {
	var initialAttributes map[string]string
	var initialID string

	getState := func(s *terraform.State) (*terraform.InstanceState, error) {
		if err := p.verifyDataSourceRead(s); err != nil {
			return nil, err
		}

		rs := s.RootModule().Resources[workspaceDriftConfigDataSourceAddress]
		if rs == nil || rs.Primary == nil {
			return nil, fmt.Errorf("data source state not found")
		}

		return rs.Primary, nil
	}

	return contractv1.DataSourceVerifierDefinition{
		VerifyRead: func(s *terraform.State) error {
			state, err := getState(s)
			if err != nil {
				return err
			}

			initialID = state.ID
			initialAttributes = maps.Clone(state.Attributes)

			return nil
		},

		VerifyIdempotency: func(s *terraform.State) error {
			state, err := getState(s)
			if err != nil {
				return err
			}

			if state.ID != initialID {
				return fmt.Errorf("data source ID changed: %q -> %q",
					initialID, state.ID)
			}

			if !maps.Equal(initialAttributes, state.Attributes) {
				return fmt.Errorf("data source attributes changed: %v -> %v",
					initialAttributes, state.Attributes)
			}

			return nil
		},
	}
}

func (p workspaceDriftConfigTests) verifyDataSourceChangedInput(s *terraform.State) error {
	p2 := p
	p2.workspace = p.workspace2
	return p2.verifyDataSourceState(s, p.runEvery)
}

func (p workspaceDriftConfigTests) prepareChangedInputFixtures() error {
	if err := p.upsertDataSourceFixtureForWorkspace(p.workspace, p.runEvery); err != nil {
		return err
	}
	return p.upsertDataSourceFixtureForWorkspace(p.workspace2, p.runEvery)
}

func (p workspaceDriftConfigTests) cleanupChangedInputFixtures() error {
	if err := p.cleanupDataSourceFixtureForWorkspace(p.workspace); err != nil {
		return err
	}
	return p.cleanupDataSourceFixtureForWorkspace(p.workspace2)
}

// These fixtures are destructive: use only a dedicated acceptance-test workspace.
func (p workspaceDriftConfigTests) prepareDataSourceFixture() error {
	return p.upsertDataSourceFixtureForWorkspace(p.workspace, p.runEvery)
}
func (p workspaceDriftConfigTests) updateDataSourceFixture() error {
	return p.upsertDataSourceFixtureForWorkspace(p.workspace, p.updatedRunEvery)
}
func (p workspaceDriftConfigTests) upsertDataSourceFixtureForWorkspace(workspace string, interval int32) error {
	acctest.TestAccConfigureProvider()
	client, parent := acctest.TestAccGetPlatformClientWithContext()
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	resp, err := client.IacmWorkspaceDriftConfigApi.UpsertIacmWorkspaceDriftConfig(ctx, client.AccountId, p.org, p.project, workspace, nextgen.IacmWorkspaceDriftConfigRequestBody{PipelineId: p.pipeline, Provisioner: "opentofu", RunEvery: interval, RunEveryUnit: p.runEveryUnit})
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("upsert data source fixture (workspace=%s): %w", workspace, err)
	}
	return p.waitForDataSourceFixtureForWorkspace(ctx, workspace, true, interval)
}
func (p workspaceDriftConfigTests) cleanupDataSourceFixture() error {
	return p.cleanupDataSourceFixtureForWorkspace(p.workspace)
}
func (p workspaceDriftConfigTests) cleanupDataSourceFixtureForWorkspace(workspace string) error {
	acctest.TestAccConfigureProvider()
	client, parent := acctest.TestAccGetPlatformClientWithContext()
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	resp, err := client.IacmWorkspaceDriftConfigApi.DisableIacmWorkspaceDriftConfig(ctx, client.AccountId, p.org, p.project, workspace, "opentofu")
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("disable data source fixture (workspace=%s): %w", workspace, err)
	}
	return p.waitForDataSourceFixtureForWorkspace(ctx, workspace, false, 0)
}
func (p workspaceDriftConfigTests) waitForDataSourceFixtureForWorkspace(ctx context.Context, workspace string, enabled bool, interval int32) error {
	client, _ := acctest.TestAccGetPlatformClientWithContext()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("wait for data source fixture (workspace=%s): %w", workspace, err)
		}
		got, resp, err := client.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(ctx, client.AccountId, p.org, p.project, workspace, "opentofu")
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		if err != nil {
			return fmt.Errorf("read data source fixture (workspace=%s): %w", workspace, err)
		}
		if resp == nil || resp.StatusCode != http.StatusOK {
			return fmt.Errorf("unexpected fixture GET response (workspace=%s): %v", workspace, resp)
		}
		if got.Enabled == enabled && (!enabled || (got.RunEvery == interval && got.PipelineId == p.pipeline && got.RunEveryUnit == p.runEveryUnit && got.TriggerId != "")) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for data source fixture (workspace=%s): %w", workspace, ctx.Err())
		case <-ticker.C:
		}
	}
}

var workspaceDriftConfigDataSourceDebugSettings = contractv1.DebugSettings{
	RunOnlyTests: []contractv1.TestName{
		contractv1.TestReadDataSource,
	},
}

func TestAccDataSourceIacmWorkspaceDriftConfig(t *testing.T) {
	p := workspaceDriftConfigTests{
		org:             os.Getenv("IACM_WORKSPACE_DRIFT_ORG_ID"),
		project:         os.Getenv("IACM_WORKSPACE_DRIFT_PROJECT_ID"),
		workspace:       os.Getenv("IACM_WORKSPACE_DRIFT_WORKSPACE_ID"),
		workspace2:      os.Getenv("IACM_WORKSPACE_DRIFT_WORKSPACE2_ID"),
		pipeline:        os.Getenv("IACM_WORKSPACE_DRIFT_PIPELINE_ID"),
		runEvery:        5,
		updatedRunEvery: 6,
		runEveryUnit:    "minutes",
	}
	c := contractv1.DataSourceAccTestContractV1{
		GetSerializerKey: p.serializerKey,
		GetRequiredEnv:   p.requiredEnv,
		TestCase:         acctest.GetNewResourceTestCase,
		Definitions:      workspaceDriftConfigDataSourceDefinitions(p),
		PreRun:           p.preRun,
		PostRun:          p.postRun,
	}
	if single := os.Getenv("SINGLE_TEST"); single != "" {
		c.DebugSettings = contractv1.DebugSettings{
			RunOnlyTests: []contractv1.TestName{contractv1.TestName(single)},
		}
	}
	c.Run(t)
}
