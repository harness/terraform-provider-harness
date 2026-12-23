/*
Harness Organization — Terraform Data Source Acceptance Tests (harness_platform_organization)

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

	go test ./internal/service/platform/organization/data_source_organization_acc_test.go -v -count=1 -timeout=30m

# Acceptance tests

	TestAccDataSourceOrganization
	  Create the organization with Terraform and look it up by identifier. Check
	  the identifier, description and tag count, repeat the read and verify an
	  empty plan.
	TestAccDataSourceOrganizationByName
	  Look up the Terraform-created organization by name. Repeat the attribute
	  checks and verify an empty plan.
	TestAccDataSourceOrganization_ExternallyCreated
	  Create the organization through the Harness API. Read it with a data-
	  source-only configuration, verify the ID and name and remove the fixtures
	  through the API.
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

func requiredOrganizationDataSourceEnv() []string {
	return []string{"HARNESS_ACCOUNT_ID", "HARNESS_PLATFORM_API_KEY"}
}

// Migrated from pre-framework data_source_organization_test.go::TestAccDataSourceOrganization
// to data_source_organization_acc_test.go::TestAccDataSourceOrganization/CustomReadByIdentifier.
func TestAccDataSourceOrganization(t *testing.T) {
	runOrganizationDataSource(t, "CustomReadByIdentifier", testAccDataSourceOrganization)
}

// Migrated from pre-framework data_source_organization_test.go::TestAccDataSourceOrganizationByName
// to data_source_organization_acc_test.go::TestAccDataSourceOrganizationByName/CustomReadByName.
func TestAccDataSourceOrganizationByName(t *testing.T) {
	runOrganizationDataSource(t, "CustomReadByName", testAccDataSourceOrganizationByName)
}

func runOrganizationDataSource(t *testing.T, scenario contractv1.TestName, config func(string) string) {
	t.Helper()
	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(6))
	resourceName := "data.harness_platform_organization.test"
	check := resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(resourceName, "identifier", id),
		resource.TestCheckResourceAttr(resourceName, "description", "test"),
		resource.TestCheckResourceAttr(resourceName, "tags.#", "2"),
	)
	fixtures := &organizationDataSourceFixtures{Org: id}
	contractv1.DataSourceAccTestContractV1{
		GetSerializerKey: func() string { return "organization" },
		GetRequiredEnv:   requiredOrganizationDataSourceEnv,
		PreRun:           fixtures.setup,
		TestCase:         fixtures.testCase,
		CustomTests: []contractv1.CustomTest{{
			Name: scenario,
			Configure: func(t *testing.T, tc *resource.TestCase) {
				hcl := config(id)
				tc.Steps = []resource.TestStep{
					{Config: hcl, Check: check},
					{Config: hcl, Check: resource.ComposeTestCheckFunc(check, fixtures.inspect)},
					{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
				}
			},
		}},
	}.RunScenarios(t)
}

func testAccDataSourceOrganization(id string) string {
	return fmt.Sprintf(`
		resource "harness_platform_organization" "test" {
			identifier = "%[1]s"
			name = "%[1]s"
			description = "test"
			tags = ["foo:bar", "baz:qux"]
		}

		data "harness_platform_organization" "test" {
			identifier = harness_platform_organization.test.identifier
		}
	`, id)
}

func testAccDataSourceOrganizationByName(id string) string {
	return fmt.Sprintf(`
		resource "harness_platform_organization" "test" {
			identifier = "%[1]s"
			name = "%[1]s"
			description = "test"
			tags = ["foo:bar", "baz:qux"]
		}

		data "harness_platform_organization" "test" {
			name = harness_platform_organization.test.name
		}
	`, id)
}

// The configuration contains only a data source, so Terraform cannot create
// the target on behalf of the test or take ownership during cleanup.
func TestAccDataSourceOrganization_ExternallyCreated(t *testing.T) {
	id := "lookup_" + utils.RandStringBytes(12)
	fixtures := &organizationDataSourceFixtures{Org: id}
	address := "data.harness_platform_organization.external"
	contractv1.DataSourceAccTestContractV1{
		GetSerializerKey: func() string { return "organization" },
		GetRequiredEnv:   requiredOrganizationDataSourceEnv,
		PreRun: func(t *testing.T) error {
			if err := fixtures.setup(t); err != nil {
				return err
			}
			return fixtures.createExternal()
		},
		TestCase: fixtures.testCase,
		Definitions: []contractv1.DataSourceContractDefinition{{
			TestName: contractv1.TestReadDataSource, Supported: true,
			GetTerraformConfig: func() string {
				return fmt.Sprintf(`
data "harness_platform_organization" "external" {
  identifier = %q
}
`, id)
			},
			Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(address, "id", id),
				resource.TestCheckResourceAttr(address, "name", "external_"+id),

				fixtures.inspect,
			)},
		}},
	}.RunScenarios(t)
}

// organizationDataSourceFixtures is scoped to one acceptance run. Setup is a contractv1
// PreRun hook, so the destructive-test gate runs before any API calls.
type organizationDataSourceFixtures struct {
	Org   string
	suite *testing.T
	run   string
	file  *os.File
	pause time.Duration
	mu    sync.Mutex
	owned bool
}

func (p *organizationDataSourceFixtures) setup(t *testing.T) error {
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
			if err := p.deleteFixture(); err != nil {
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

func (p *organizationDataSourceFixtures) record(event, kind, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch event {
	case "created":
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
func (p *organizationDataSourceFixtures) createExternal() error {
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

func (p *organizationDataSourceFixtures) deleteFixture() error {
	if !p.owned {
		return fmt.Errorf("fixture does not own organization")
	}
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	id := p.Org
	result, resp, err := c.OrganizationApi.DeleteOrganization(ctx, id, c.AccountId, nil)
	if err == nil && !result.Data {
		err = fmt.Errorf("organization %s was not deleted", id)
	}
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		p.record("cleanup_failed", "organization", id)
		return err
	}
	return p.record("deleted", "organization", id)
}

// testCase instruments only this run's provider factory, including the
// organization created by HCL. The shared provider and its schemas stay unchanged.
func (p *organizationDataSourceFixtures) testCase(t *testing.T) resource.TestCase {
	tc := acctest.GetNewResourceTestCase(t)
	tc.ProviderFactories = map[string]func() (*schema.Provider, error){
		"harness": func() (*schema.Provider, error) {
			provider, err := acctest.ProviderFactories["harness"]()
			if err != nil {
				return nil, err
			}

			r := provider.ResourcesMap["harness_platform_organization"]
			create, remove := r.CreateContext, r.DeleteContext
			r.CreateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
				id := d.Get("identifier").(string)
				if id == "" || id != p.Org {
					return diag.Errorf("unexpected organization fixture %q", id)
				}
				if err := p.record("creating", "organization", id); err != nil {
					return diag.FromErr(err)
				}
				diags := create(ctx, d, meta)
				if diags.HasError() {
					p.record("apply_failed", "organization", id)
				} else {
					p.record("created", "organization", id)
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
func (p *organizationDataSourceFixtures) inspect(_ *terraform.State) error {
	if p.pause > 0 {
		p.suite.Logf("Inspect org=%s in Harness for %s before cleanup", p.Org, p.pause)
		if deadline, ok := p.suite.Deadline(); ok && time.Until(deadline) < p.pause+30*time.Second {
			return fmt.Errorf("inspection would exceed test timeout, increase -timeout")
		}
		time.Sleep(p.pause)
	}
	return nil
}
