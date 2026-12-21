package iacm_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// TestAccResourceIacmWorkspaceDriftConfig_StartTime uses the same IACM_WORKSPACE_DRIFT_* fixtures as
// the contract suite and the second workspace, so the two never share a schedule.
func TestAccResourceIacmWorkspaceDriftConfig_StartTime(t *testing.T) {
	org := os.Getenv("IACM_WORKSPACE_DRIFT_ORG_ID")
	project := os.Getenv("IACM_WORKSPACE_DRIFT_PROJECT_ID")
	workspace := os.Getenv("IACM_WORKSPACE_DRIFT_WORKSPACE2_ID")
	pipeline := os.Getenv("IACM_WORKSPACE_DRIFT_PIPELINE_ID")
	if org == "" || project == "" || workspace == "" || pipeline == "" {
		t.Skip("IACM_WORKSPACE_DRIFT_{ORG,PROJECT,WORKSPACE2,PIPELINE}_ID are not all set")
	}

	config := func(unit string, runEvery int, startTime string) string {
		return fmt.Sprintf(`resource "harness_platform_iacm_workspace_drift_config" "test" {
  org_id           = %q
  project_id       = %q
  workspace_id     = %q
  provisioner_type = "opentofu"
  pipeline_id      = %q
  run_every        = %d
  run_every_unit   = %q
  %s
}`, org, project, workspace, pipeline, runEvery, unit, startTime)
	}
	remote := func(unit, startTime string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			c, ctx := acctest.TestAccGetPlatformClientWithContext()
			got, _, err := c.IacmWorkspaceDriftConfigApi.GetIacmWorkspaceDriftConfig(ctx, c.AccountId, org, project, workspace, "opentofu")
			if err != nil {
				return err
			}
			if !got.Enabled || got.RunEveryUnit != unit || got.StartTime != startTime {
				return fmt.Errorf("remote enabled=%v unit=%q start_time=%q, want unit=%q start_time=%q",
					got.Enabled, got.RunEveryUnit, got.StartTime, unit, startTime)
			}
			return nil
		}
	}
	const address = "harness_platform_iacm_workspace_drift_config.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("days", 1, `start_time       = "06:30"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "start_time", "06:30"),
					remote("days", "06:30"),
				),
			},
			{
				Config: config("days", 1, `start_time       = "09:00"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "start_time", "09:00"),
					remote("days", "09:00"),
				),
			},
			{
				Config:                  config("days", 1, `start_time       = "09:00"`),
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           fmt.Sprintf("%s/%s/%s/opentofu", org, project, workspace),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"trigger_id"},
			},
			{
				// Omitting start_time keeps the current value.
				Config: config("days", 2, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "start_time", "09:00"),
					remote("days", "09:00"),
				),
			},
			{
				Config: config("hours", 6, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "start_time", ""),
					remote("hours", ""),
				),
			},
			{
				// With no previous start_time, the backend default is read back.
				Config: config("days", 1, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "start_time", "00:00"),
					remote("days", "00:00"),
				),
			},
			{
				Config:      config("hours", 6, `start_time       = "06:30"`),
				ExpectError: regexp.MustCompile(`start_time is only supported when run_every_unit is "days"`),
			},
		},
	})
}
