package pipeline_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/harness-openapi-go-client/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"

	"github.com/harness/terraform-provider-harness/internal/acctest"
)

// Account and org pipelines, input sets and triggers need the
// PIPE_ACCOUNT_ORG_LEVEL_PIPELINES flag on the test account, and V1 YAML.

func TestAccResourcePipeline_OrgScope(t *testing.T) {
	testAccScopedPipelineChildren(t, true)
}

func TestAccResourcePipeline_AccountScope(t *testing.T) {
	testAccScopedPipelineChildren(t, false)
}

func testAccScopedPipelineChildren(t *testing.T, orgScope bool) {
	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(6))
	pipelineName := "harness_platform_pipeline.test"
	inputSetName := "harness_platform_input_set.test"
	triggerName := "harness_platform_triggers.test"

	orgCheck := resource.TestCheckResourceAttr(pipelineName, "org_id", "")
	if orgScope {
		orgCheck = resource.TestCheckResourceAttr(pipelineName, "org_id", id)
	}

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccScopedPipelineDestroy(pipelineName, inputSetName, triggerName),
		Steps: []resource.TestStep{
			{
				Config: testAccScopedPipelineConfig(id, id, orgScope),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pipelineName, "id", id),
					resource.TestCheckResourceAttr(pipelineName, "name", id),
					resource.TestCheckResourceAttr(pipelineName, "project_id", ""),
					orgCheck,
					resource.TestCheckResourceAttr(inputSetName, "id", id),
					resource.TestCheckResourceAttr(inputSetName, "pipeline_id", id),
					resource.TestCheckResourceAttr(triggerName, "id", id),
					resource.TestCheckResourceAttr(triggerName, "target_id", id),
					resource.TestCheckResourceAttr("data.harness_platform_pipeline.test", "name", id),
					resource.TestCheckResourceAttr("data.harness_platform_input_set.test", "name", id),
					resource.TestCheckResourceAttr("data.harness_platform_triggers.test", "name", id),
				),
			},
			{
				Config: testAccScopedPipelineConfig(id, id+"_updated", orgScope),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pipelineName, "name", id+"_updated"),
					resource.TestCheckResourceAttr(inputSetName, "name", id+"_updated"),
					resource.TestCheckResourceAttr(triggerName, "name", id+"_updated"),
				),
			},
			{
				ResourceName:            pipelineName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       acctest.ScopedResourceImportStateIdFunc(pipelineName, ""),
				ImportStateVerifyIgnore: []string{"git_details.0.commit_message", "git_details.0.connector_ref", "git_details.0.store_type", "git_details.0.is_harness_code_repo", "yaml_version"},
			},
			{
				ResourceName:      inputSetName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: acctest.ScopedResourceImportStateIdFunc(inputSetName, "pipeline_id"),
			},
			{
				ResourceName:            triggerName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       acctest.ScopedResourceImportStateIdFunc(triggerName, "target_id"),
				ImportStateVerifyIgnore: []string{"ignore_error", "if_match", "description", "tags", "webhook_url"},
			},
		},
	})
}

func testAccScopedPipelineDestroy(pipelineName, inputSetName, triggerName string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		pipeline := acctest.TestAccGetResource(pipelineName, state)
		inputSet := acctest.TestAccGetResource(inputSetName, state)
		trigger := acctest.TestAccGetResource(triggerName, state)
		c, ctx := acctest.TestAccGetClientWithContext()
		org := pipeline.Primary.Attributes["org_id"]
		acc := optional.NewString(c.AccountId)
		var httpResp *http.Response
		var err error

		if org != "" {
			_, httpResp, err = c.OrgPipelinesApi.GetPipelineOrg(ctx, org, pipeline.Primary.ID, &nextgen.OrgPipelinesApiGetPipelineOrgOpts{HarnessAccount: acc})
		} else {
			_, httpResp, err = c.AccountPipelinesApi.GetPipelineAcc(ctx, pipeline.Primary.ID, &nextgen.AccountPipelinesApiGetPipelineAccOpts{HarnessAccount: acc})
		}
		if err := checkScopedDestroy("pipeline", pipeline.Primary.ID, httpResp, err); err != nil {
			return err
		}

		if org != "" {
			_, httpResp, err = c.OrgInputSetsApi.GetInputSetOrg(ctx, org, inputSet.Primary.ID, pipeline.Primary.ID, &nextgen.OrgInputSetsApiGetInputSetOrgOpts{HarnessAccount: acc})
		} else {
			_, httpResp, err = c.AccountInputSetsApi.GetInputSetAccount(ctx, inputSet.Primary.ID, pipeline.Primary.ID, &nextgen.AccountInputSetsApiGetInputSetAccountOpts{HarnessAccount: acc})
		}
		if err := checkScopedDestroy("input set", inputSet.Primary.ID, httpResp, err); err != nil {
			return err
		}

		if org != "" {
			_, httpResp, err = c.OrgTriggersApi.GetTriggerOrg(ctx, org, pipeline.Primary.ID, trigger.Primary.ID, &nextgen.OrgTriggersApiGetTriggerOrgOpts{HarnessAccount: acc})
		} else {
			_, httpResp, err = c.AccountTriggersApi.GetTriggerAccount(ctx, pipeline.Primary.ID, trigger.Primary.ID, &nextgen.AccountTriggersApiGetTriggerAccountOpts{HarnessAccount: acc})
		}
		return checkScopedDestroy("trigger", trigger.Primary.ID, httpResp, err)
	}
}

func checkScopedDestroy(kind, id string, httpResp *http.Response, err error) error {
	if err == nil {
		return fmt.Errorf("found %s %s", kind, id)
	}
	if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("checking %s %s deletion: %w", kind, id, err)
}

func TestCheckScopedDestroy(t *testing.T) {
	if err := checkScopedDestroy("pipeline", "id", nil, nil); err == nil {
		t.Fatal("expected an existing resource to fail the destroy check")
	}
	if err := checkScopedDestroy("pipeline", "id", &http.Response{StatusCode: http.StatusNotFound}, fmt.Errorf("not found")); err != nil {
		t.Fatalf("expected 404 to confirm deletion: %v", err)
	}
	if err := checkScopedDestroy("pipeline", "id", &http.Response{StatusCode: http.StatusInternalServerError}, fmt.Errorf("server error")); err == nil {
		t.Fatal("expected a non-404 error to fail the destroy check")
	}
	if err := checkScopedDestroy("pipeline", "id", nil, fmt.Errorf("network error")); err == nil {
		t.Fatal("expected a missing HTTP response to fail the destroy check")
	}
}

func testAccScopedPipelineConfig(id, name string, orgScope bool) string {
	org := ""
	orgRef := ""
	orgYaml := ""
	if orgScope {
		org = fmt.Sprintf(`
		resource "harness_platform_organization" "test" {
			identifier = "%[1]s"
			name       = "%[1]s"
		}`, id)
		orgRef = "org_id = harness_platform_organization.test.id"
		orgYaml = fmt.Sprintf("orgIdentifier: %s", id)
	}
	return fmt.Sprintf(`
		%[3]s

		resource "harness_platform_pipeline" "test" {
			identifier   = "%[1]s"
			name         = "%[2]s"
			%[4]s
			yaml_version = "1"
			yaml         = <<-EOT
				version: 1
				pipeline:
				  inputs:
				    greeting:
				      type: string
				      default: hello
				  stages:
				    - steps:
				        - run:
				            script: echo <+inputs.greeting>
			EOT
		}

		resource "harness_platform_input_set" "test" {
			identifier  = "%[1]s"
			name        = "%[2]s"
			%[4]s
			pipeline_id = harness_platform_pipeline.test.id
			yaml        = <<-EOT
				version: 1
				name: %[2]s
				inputs:
				  greeting: hi
			EOT
		}

		resource "harness_platform_triggers" "test" {
			identifier = "%[1]s"
			name       = "%[2]s"
			%[4]s
			target_id  = harness_platform_pipeline.test.id
			yaml       = <<-EOT
				trigger:
				  name: %[2]s
				  identifier: %[1]s
				  enabled: false
				  %[5]s
				  pipelineIdentifier: %[1]s
				  source:
				    type: Scheduled
				    spec:
				      type: Cron
				      spec:
				        expression: 0 0 1 1 *
			EOT
		}

		data "harness_platform_pipeline" "test" {
			identifier = harness_platform_pipeline.test.id
			%[4]s
		}

		data "harness_platform_input_set" "test" {
			identifier  = harness_platform_input_set.test.id
			%[4]s
			pipeline_id = harness_platform_pipeline.test.id
		}

		data "harness_platform_triggers" "test" {
			identifier = harness_platform_triggers.test.id
			%[4]s
			target_id  = harness_platform_pipeline.test.id
		}
	`, id, name, org, orgRef, orgYaml)
}
