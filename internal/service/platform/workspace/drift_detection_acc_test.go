package workspace_test

import (
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// TestAccResourceWorkspaceDriftDetection needs a project that already has a drift pipeline and a
// Harness Code repository:
//
//	IACM_WORKSPACE_DRIFT_ORG_ID, IACM_WORKSPACE_DRIFT_PROJECT_ID, IACM_WORKSPACE_DRIFT_PIPELINE_ID,
//	IACM_WORKSPACE_DRIFT_REPOSITORY
func TestAccResourceWorkspaceDriftDetection(t *testing.T) {
	for _, name := range []string{
		"IACM_WORKSPACE_DRIFT_ORG_ID", "IACM_WORKSPACE_DRIFT_PROJECT_ID",
		"IACM_WORKSPACE_DRIFT_PIPELINE_ID", "IACM_WORKSPACE_DRIFT_REPOSITORY",
	} {
		if os.Getenv(name) == "" {
			t.Skipf("%s is not set", name)
		}
	}

	resourceName := "harness_platform_workspace.test"
	id := fmt.Sprintf("driftdetection_%s", utils.RandStringBytes(5))
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccResourceWorkspaceDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccWorkspaceDriftDetection(id, "initial", "enabled = true", `run_every_unit = "days"`, `start_time = "06:30"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.run_every_unit", "days"),
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.start_time", "06:30"),
					resource.TestCheckResourceAttrSet(resourceName, "drift_detection.0.trigger_id"),
					testAccCheckWorkspaceDriftDetectionRemote(resourceName, true, "days", "06:30"),
				),
			},
			{
				Config: testAccWorkspaceDriftDetection(id, "initial", "enabled = true", `run_every_unit = "days"`, `start_time = "09:00"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.start_time", "09:00"),
					testAccCheckWorkspaceDriftDetectionRemote(resourceName, true, "days", "09:00"),
				),
			},
			{
				// A workspace-only change must not disable the schedule.
				Config: testAccWorkspaceDriftDetection(id, "changed", "enabled = true", `run_every_unit = "days"`, `start_time = "09:00"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "changed"),
					testAccCheckWorkspaceDriftDetectionRemote(resourceName, true, "days", "09:00"),
				),
			},
			{
				Config: testAccWorkspaceDriftDetection(id, "changed", "enabled = true", `run_every_unit = "hours"`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.run_every_unit", "hours"),
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.start_time", ""),
					testAccCheckWorkspaceDriftDetectionRemote(resourceName, true, "hours", ""),
				),
			},
			{
				Config: testAccWorkspaceDriftDetection(id, "changed", "enabled = false", `run_every_unit = "hours"`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "drift_detection.0.enabled", "false"),
					testAccCheckWorkspaceDriftDetectionRemote(resourceName, false, "", ""),
				),
			},
		},
	})
}

// testAccCheckWorkspaceDriftDetectionRemote reads the drift schedule straight from the API.
func testAccCheckWorkspaceDriftDetectionRemote(resourceName string, enabled bool, unit, startTime string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		r := acctest.TestAccGetResource(resourceName, state)
		c, ctx := acctest.TestAccGetPlatformClientWithContext()
		got, resp, err := c.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(
			ctx, c.AccountId,
			r.Primary.Attributes["org_id"], r.Primary.Attributes["project_id"], r.Primary.ID,
			r.Primary.Attributes["provisioner_type"],
		)
		if resp != nil && resp.StatusCode == http.StatusNotFound && !enabled {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get workspace drift config: %w", err)
		}
		if got.Enabled != enabled {
			return fmt.Errorf("remote enabled = %v, want %v", got.Enabled, enabled)
		}
		if enabled && (got.RunEveryUnit != unit || got.StartTime != startTime) {
			return fmt.Errorf("remote schedule unit=%q start_time=%q, want unit=%q start_time=%q",
				got.RunEveryUnit, got.StartTime, unit, startTime)
		}
		return nil
	}
}

func testAccWorkspaceDriftDetection(id, description, enabled, unit, startTime string) string {
	return fmt.Sprintf(`
		resource "harness_platform_workspace" "test" {
			identifier        = %[1]q
			name              = %[1]q
			description       = %[2]q
			org_id            = %[6]q
			project_id        = %[7]q
			provisioner_type  = "opentofu"
			repository        = %[8]q
			repository_branch = "main"
			default_pipelines = { drift = %[9]q }

			drift_detection {
				%[3]s
				pipeline_id = %[9]q
				run_every   = 1
				%[4]s
				%[5]s
			}
		}
	`, id, description, enabled, unit, startTime,
		os.Getenv("IACM_WORKSPACE_DRIFT_ORG_ID"), os.Getenv("IACM_WORKSPACE_DRIFT_PROJECT_ID"),
		os.Getenv("IACM_WORKSPACE_DRIFT_REPOSITORY"), os.Getenv("IACM_WORKSPACE_DRIFT_PIPELINE_ID"))
}
