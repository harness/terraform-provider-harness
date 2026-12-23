/*
Harness Organization — Terraform Resource Acceptance Tests (harness_platform_organization)

# Run all tests in this file

Use a dedicated test account. These tests create and delete Harness resources.
Replace the two placeholders and run this block in Bash from the repository root.

	export TF_ACC=1
	export HARNESS_ACC_ALLOW_DESTRUCTIVE=yes
	export HARNESS_ACCOUNT_ID='<account-id>'
	export HARNESS_PLATFORM_API_KEY='<pat-or-sa-key>'
	# export HARNESS_IACM_TEST_LOG_PATH=/tmp/harness-tests
	# export HARNESS_ACC_INSPECT_DURATION=2m

	# Check required variables in Bash without printing their values.
	for v in TF_ACC HARNESS_ACC_ALLOW_DESTRUCTIVE HARNESS_ACCOUNT_ID HARNESS_PLATFORM_API_KEY; do
	  if [ -n "${!v:-}" ]; then echo "$v=(set)"; else echo "$v=(MISSING)"; fi
	done

	go test ./internal/service/platform/organization/resource_organization_acc_test.go -v -count=1 -timeout=30m

# Acceptance tests

	TestAccResourceOrganization
	  Create the organization, update its name and import it using its
	  identifier. Compare the imported state with the updated state before
	  destruction.
	TestAccResourceOrganization_DeleteUnderlyingResource
	  Delete the managed organization through the Harness API. Verify that
	  planning the unchanged configuration proposes recreation.
	TestAccResourceOrganization_AutoImportExternallyCreated
	  Create the organization through the API. Expect diff_if_exists to report
	  the name change. Apply auto_import_if_exists, verify the name, description
	  and tags in state and Harness, then check for an empty plan and verify
	  deletion.
*/
package organization_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func requiredOrganizationEnv() []string {
	return []string{"HARNESS_ACCOUNT_ID", "HARNESS_PLATFORM_API_KEY"}
}

func organizationContract(fixtures *organizationResourceFixtures) contractv1.ResourceAccTestContractV1 {
	return contractv1.ResourceAccTestContractV1{
		GetSerializerKey: func() string { return "organization" },
		GetRequiredEnv:   requiredOrganizationEnv,
		PreRun:           fixtures.setup,
		TestCase:         fixtures.testCase,
	}
}

const organizationAddress = "harness_platform_organization.test"

func checkOrganization(id, name string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(organizationAddress, "id", id),
		resource.TestCheckResourceAttr(organizationAddress, "name", name),
	)
}

// Migrated from pre-framework resource_organization_test.go::TestAccResourceOrganization
// to resource_organization_acc_test.go::TestAccResourceOrganization/CustomLifecycleWithImport.
func TestAccResourceOrganization(t *testing.T) {
	name := t.Name()
	id := name + "_" + utils.RandStringBytes(5)
	updated := name + "_updated"
	fixtures := &organizationResourceFixtures{Org: id}
	suite := organizationContract(fixtures)
	suite.CustomTests = []contractv1.CustomTest{{
		Name: "CustomLifecycleWithImport",
		Configure: func(t *testing.T, tc *resource.TestCase) {
			tc.CheckDestroy = testAccOrganizationDestroy(id)
			tc.Steps = []resource.TestStep{
				{Config: testAccResourceOrganization(id, name), Check: checkOrganization(id, name)},
				{Config: testAccResourceOrganization(id, updated), Check: resource.ComposeTestCheckFunc(checkOrganization(id, updated), fixtures.inspect)},
				{
					ResourceName:      organizationAddress,
					ImportState:       true,
					ImportStateVerify: true,
				},
			}
		},
	}}
	suite.RunScenarios(t)
}

// Migrated from pre-framework resource_organization_test.go::TestAccResourceOrganization_DeleteUnderlyingResource
// to resource_organization_acc_test.go::TestAccResourceOrganization_DeleteUnderlyingResource/CustomPlanAfterExternalDelete.
func TestAccResourceOrganization_DeleteUnderlyingResource(t *testing.T) {
	id := t.Name() + "_" + utils.RandStringBytes(5)
	fixtures := &organizationResourceFixtures{Org: id}
	config := testAccResourceOrganization(id, id)
	suite := organizationContract(fixtures)
	suite.CustomTests = []contractv1.CustomTest{{
		Name: "CustomPlanAfterExternalDelete",
		Configure: func(t *testing.T, tc *resource.TestCase) {
			tc.CheckDestroy = testAccOrganizationDestroy(id)
			tc.Steps = []resource.TestStep{
				{Config: config, Check: resource.ComposeTestCheckFunc(checkOrganization(id, id), fixtures.inspect)},
				{
					PreConfig: func() {
						if err := fixtures.delete(); err != nil {
							t.Fatalf("delete underlying organization: %v", err)
						}
					},
					Config: config, PlanOnly: true, ExpectNonEmptyPlan: true,
				},
			}
		},
	}}
	suite.RunScenarios(t)
}

func TestAccResourceOrganization_AutoImportExternallyCreated(t *testing.T) {
	id := "hsf193_" + utils.RandStringBytes(12)
	name := "managed_" + id
	fixtures := &organizationResourceFixtures{Org: id}
	suite := organizationContract(fixtures)
	suite.Definitions = []contractv1.ContractDefinition{{
		TestName: contractv1.TestAutoImportResource, Supported: true,
		ExternalAction: fixtures.createExternal,
		GetTerraformConfig: func() string {
			return fmt.Sprintf(`
resource "harness_platform_organization" "test" {
 identifier = "%[1]s"
 name = "%[2]s"
 description = "reconciled"
 tags = ["owner:platform"]
}
`, id, name)
		},
		ExpectError: regexp.MustCompile("(?s)diff_if_exists:.*external_" + id + ".*" + name),
		Verifiers: contractv1.VerifierDefinition{
			VerifyUpdated: resource.ComposeTestCheckFunc(
				checkOrganization(id, name),
				resource.TestCheckResourceAttr(organizationAddress, "description", "reconciled"),
				resource.TestCheckResourceAttr(organizationAddress, "tags.#", "1"),
				func(state *terraform.State) error {
					obj, err := testAccGetOrganization(organizationAddress, state)
					if err != nil {
						return err
					}
					if obj == nil || obj.Identifier != id || obj.Name != name || obj.Description != "reconciled" || obj.Tags["owner"] != "platform" {
						return fmt.Errorf("external organization %s did not reconcile", id)
					}
					return nil
				}, fixtures.inspect),
			VerifyDeleted: testAccOrganizationDestroy(id),
		},
	}}
	suite.RunScenarios(t)
}

func testAccGetOrganization(resourceName string, state *terraform.State) (*nextgen.Organization, error) {
	r := acctest.TestAccGetResource(resourceName, state)
	if r == nil || r.Primary == nil {
		return nil, fmt.Errorf("missing state for %s", resourceName)
	}
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	id := r.Primary.ID

	resp, _, err := c.OrganizationApi.GetOrganization(ctx, id, c.AccountId)
	if err != nil {
		return nil, err
	}

	if resp.Data == nil {
		return nil, fmt.Errorf("missing organization response")
	}
	return resp.Data.Organization, nil
}

// Terraform can already have dropped the state entry after external deletion.
func testAccOrganizationDestroy(id string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		c, ctx := acctest.TestAccGetPlatformClientWithContext()
		_, resp, err := c.OrganizationApi.GetOrganization(ctx, id, c.AccountId)
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("organization %s still exists", id)
	}
}

func testAccResourceOrganization(id string, name string) string {
	return fmt.Sprintf(`
		resource "harness_platform_organization" "test" {
			identifier = "%[1]s"
			name = "%[2]s"
			description = "test"
			tags = ["foo:bar", "baz:qux"]
		}
`, id, name)
}

// organizationResourceFixtures is scoped to one acceptance run. Setup is a contractv1
// PreRun hook, so the destructive-test gate runs before any API calls.
type organizationResourceFixtures struct {
	Org   string
	suite *testing.T
	run   string
	file  *os.File
	pause time.Duration
	mu    sync.Mutex
	owned bool
}

func (p *organizationResourceFixtures) setup(t *testing.T) error {
	t.Helper()
	if os.Getenv("TF_ACC") != "1" || os.Getenv("HARNESS_ACC_ALLOW_DESTRUCTIVE") != "yes" {
		return fmt.Errorf("platform fixtures require TF_ACC=1 and HARNESS_ACC_ALLOW_DESTRUCTIVE=yes")
	}
	if value := os.Getenv("HARNESS_ACC_INSPECT_DURATION"); value != "" {
		duration, err := time.ParseDuration(value)
		if err != nil || duration < 0 {
			return fmt.Errorf("invalid HARNESS_ACC_INSPECT_DURATION %q", value)
		}
		p.pause = duration
	}
	// Isolate regular CRUD tests from any ambient adoption policy.
	t.Setenv("HARNESS_IMPORT_STRATEGY", "")
	acctest.TestAccPreCheck(t)
	p.suite = t
	p.run = "hsf193_" + strings.ToLower(rand.Text()[:12])
	if dir := os.Getenv("HARNESS_IACM_TEST_LOG_PATH"); dir != "" {
		stamp := time.Now().Format("01-02-15-04-05")
		dir = strings.ReplaceAll(dir, "<MM-dd-hh-mm-ss>", stamp)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		path := filepath.Join(dir, p.run+"-"+stamp+".jsonl")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		p.file = file
		t.Logf("Fixture journal %s", path)
	}
	t.Cleanup(func() {
		// Terraform normally removes managed resources. Recover external fixtures
		// and partially applied resources in dependency order.
		if p.owned {
			if err := p.deleteFixture(true); err != nil {
				t.Errorf("clean up organization: %v", err)
			}
		}
		outcome := "passed"
		if t.Failed() {
			outcome = "failed"
		} else if t.Skipped() {
			outcome = "skipped"
		}
		p.record(outcome, "run", p.run)
		if p.file != nil {
			if err := p.file.Close(); err != nil {
				t.Errorf("close fixture journal: %v", err)
			}
		}
	})
	return p.record("started", "run", p.run)
}

func (p *organizationResourceFixtures) record(event, kind, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch event {
	case "created", "adopted":
		p.owned = true
	case "deleted":
		p.owned = false
	}
	p.suite.Logf("%s %s %s (org=%s)", event, kind, id, p.Org)
	if p.file == nil {
		return nil
	}
	err := json.NewEncoder(p.file).Encode(map[string]string{
		"time": time.Now().Format(time.RFC3339Nano), "run": p.run, "suite": p.suite.Name(),
		"account": os.Getenv("HARNESS_ACCOUNT_ID"), "org": p.Org,
		"event": event, "kind": kind, "id": id,
	})
	if err == nil {
		err = p.file.Sync()
	}
	if err != nil {
		p.suite.Errorf("write fixture journal: %v", err)
	}
	return err
}

// createExternal seeds a target before Terraform
// sees the configuration. Only successful creates become cleanup candidates.
func (p *organizationResourceFixtures) createExternal() error {
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	name := "external_" + p.Org
	if err := p.record("creating", "organization", p.Org); err != nil {
		return err
	}
	_, _, err := c.OrganizationApi.PostOrganization(ctx, nextgen.OrganizationRequest{Organization: &nextgen.Organization{Identifier: p.Org, Name: name}}, c.AccountId)
	if err != nil {
		p.record("create_failed", "organization", p.Org)
		return err
	}
	return p.record("created", "organization", p.Org)
}

// delete requires a successful external deletion. Only teardown tolerates
// a resource already removed by Terraform.
func (p *organizationResourceFixtures) delete() error {
	return p.deleteFixture(false)
}

func (p *organizationResourceFixtures) deleteFixture(cleanup bool) error {
	if !p.owned {
		return fmt.Errorf("fixture does not own organization")
	}
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	id := p.Org
	result, resp, err := c.OrganizationApi.DeleteOrganization(ctx, id, c.AccountId, nil)
	if err == nil && !result.Data {
		err = fmt.Errorf("organization %s was not deleted", id)
	}
	if err != nil && (!cleanup || resp == nil || resp.StatusCode != http.StatusNotFound) {
		p.record("cleanup_failed", "organization", id)
		return err
	}
	return p.record("deleted", "organization", id)
}

// testCase instruments only this run's provider factory, including the
// organization created by HCL. The shared provider and its schemas stay unchanged.
func (p *organizationResourceFixtures) testCase(t *testing.T) resource.TestCase {
	tc := acctest.GetNewResourceTestCase(t)
	tc.ProviderFactories = map[string]func() (*schema.Provider, error){
		"harness": func() (*schema.Provider, error) {
			provider, err := acctest.ProviderFactories["harness"]()
			if err != nil {
				return nil, err
			}

			r := provider.ResourcesMap["harness_platform_organization"]
			create, update, remove := r.CreateContext, r.UpdateContext, r.DeleteContext
			r.CreateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
				id := d.Get("identifier").(string)
				if id == "" || id != p.Org {
					return diag.Errorf("unexpected organization fixture %q", id)
				}
				p.mu.Lock()
				existing := p.owned
				p.mu.Unlock()
				before, after := "creating", "created"
				if existing {
					before, after = "adopting", "adopted"
				}
				if err := p.record(before, "organization", id); err != nil {
					return diag.FromErr(err)
				}
				diags := create(ctx, d, meta)
				if diags.HasError() {
					after = "apply_failed"
				}
				p.record(after, "organization", id)
				return diags
			}
			r.UpdateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
				diags := update(ctx, d, meta)
				if !diags.HasError() {
					p.record("updated", "organization", d.Id())
				}
				return diags
			}
			r.DeleteContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
				id := d.Id()
				diags := remove(ctx, d, meta)
				if diags.HasError() {
					p.record("cleanup_failed", "organization", id)
				} else {
					p.record("deleted", "organization", id)
				}
				return diags
			}
			return provider, nil
		},
	}
	return tc
}

// inspect is a final state check before Terraform destroys the fixtures.
func (p *organizationResourceFixtures) inspect(_ *terraform.State) error {
	if p.pause > 0 {
		p.suite.Logf("Inspect org=%s in Harness for %s before cleanup", p.Org, p.pause)
		if deadline, ok := p.suite.Deadline(); ok && time.Until(deadline) < p.pause+30*time.Second {
			return fmt.Errorf("inspection would exceed test timeout, increase -timeout")
		}
		time.Sleep(p.pause)
	}
	return nil
}
