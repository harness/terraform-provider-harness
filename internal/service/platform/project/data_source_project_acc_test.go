/*
Harness Project — Terraform Data Source Acceptance Tests (harness_platform_project)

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

	go test ./internal/service/platform/project/data_source_project_acc_test.go -v -count=1 -timeout=30m

# Acceptance tests

	TestAccDataSourceProject
	  Create the project with Terraform and look it up by identifier. Check the
	  identifier, organization, color, name, description and tag count, repeat
	  the read and verify an empty plan.
	TestAccDataSourceProjectByName
	  Look up the Terraform-created project by name. Repeat the attribute checks
	  and verify an empty plan.
	TestAccDataSourceProjectList
	  List projects under the new organization and check the first project’s
	  identifier and name.
	TestAccDataSourceProject_ExternallyCreated
	  Create the parent organization and project through the Harness API. Read it
	  with a data-source-only configuration, verify the ID, name and parent
	  organization and remove the fixtures through the API.
*/
package project_test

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

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func requiredProjectDataSourceEnv() []string {
	return []string{"HARNESS_ACCOUNT_ID", "HARNESS_PLATFORM_API_KEY"}
}

func projectDataSourceContract(fixtures *projectDataSourceFixtures) contractv1.DataSourceAccTestContractV1 {
	return contractv1.DataSourceAccTestContractV1{
		GetSerializerKey: func() string { return "project" },
		GetRequiredEnv:   requiredProjectDataSourceEnv,
		PreRun:           fixtures.setup,
		TestCase:         fixtures.testCase,
	}
}

// Migrated from data_source_project_test.go.
func TestAccDataSourceProject(t *testing.T) {
	runProjectDataSource(t, "identifier")
}

func TestAccDataSourceProjectByName(t *testing.T) {
	runProjectDataSource(t, "name")
}

func runProjectDataSource(t *testing.T, lookup string) {
	t.Helper()
	id := t.Name() + "_" + utils.RandStringBytes(6)
	name := "lookup_" + id
	fixtures := &projectDataSourceFixtures{Org: "parent_" + id, Project: id}
	const address = "data.harness_platform_project.test"
	check := resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(address, "id", id),
		resource.TestCheckResourceAttr(address, "identifier", id),
		resource.TestCheckResourceAttr(address, "org_id", fixtures.Org),
		resource.TestCheckResourceAttr(address, "color", "#0063F7"),
		resource.TestCheckResourceAttr(address, "name", name),
		resource.TestCheckResourceAttr(address, "description", ""),
		resource.TestCheckResourceAttr(address, "tags.#", "0"),
	)
	suite := projectDataSourceContract(fixtures)
	suite.Definitions = []contractv1.DataSourceContractDefinition{{
		TestName:  contractv1.TestIdempotencyDataSource,
		Supported: true,
		GetTerraformConfig: func() string {
			return fmt.Sprintf(`
resource "harness_platform_organization" "test" {
  identifier = %[1]q
  name       = %[1]q
}

resource "harness_platform_project" "test" {
  identifier = %[2]q
  org_id     = harness_platform_organization.test.id
  name       = %[3]q
  color      = "#0063F7"
}

data "harness_platform_project" "test" {
  %[4]s = harness_platform_project.test.%[4]s
  org_id = harness_platform_organization.test.id
}
`, fixtures.Org, id, name, lookup)
		},
		Verifiers: contractv1.DataSourceVerifierDefinition{
			VerifyRead:        check,
			VerifyIdempotency: resource.ComposeTestCheckFunc(check, fixtures.inspect),
		},
	}}
	suite.RunScenarios(t)
}

// Migrated from data_source_project_list_test.go.
func TestAccDataSourceProjectList(t *testing.T) {
	id := t.Name() + "_" + utils.RandStringBytes(6)
	name := "listed_" + id
	fixtures := &projectDataSourceFixtures{Org: "parent_" + id, Project: id}
	const address = "data.harness_platform_project_list.test"
	suite := projectDataSourceContract(fixtures)
	suite.Definitions = []contractv1.DataSourceContractDefinition{{
		TestName:  contractv1.TestReadDataSource,
		Supported: true,
		GetTerraformConfig: func() string {
			return fmt.Sprintf(`
resource "harness_platform_organization" "test" {
  identifier = %[1]q
  name       = %[1]q
}

resource "harness_platform_project" "test" {
  identifier = %[2]q
  org_id     = harness_platform_organization.test.id
  name       = %[3]q
}

data "harness_platform_project_list" "test" {
  org_id = harness_platform_project.test.org_id
}
`, fixtures.Org, id, name)
		},
		Verifiers: contractv1.DataSourceVerifierDefinition{
			VerifyRead: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(address, "projects.0.identifier", id),
				resource.TestCheckResourceAttr(address, "projects.0.name", name),
				fixtures.inspect,
			),
		},
	}}
	suite.RunScenarios(t)
}

// The configuration contains only a data source, so Terraform cannot create
// the target on behalf of the test or take ownership during cleanup.
func TestAccDataSourceProject_ExternallyCreated(t *testing.T) {
	id := "lookup_" + utils.RandStringBytes(12)
	fixtures := &projectDataSourceFixtures{Org: "parent_" + id, Project: id}
	address := "data.harness_platform_project.external"
	suite := projectDataSourceContract(fixtures)
	suite.Definitions = []contractv1.DataSourceContractDefinition{{
		TestName:  contractv1.TestReadDataSource,
		Supported: true,
		PreTest:   fixtures.createExternal,
		GetTerraformConfig: func() string {
			return fmt.Sprintf(`
data "harness_platform_project" "external" {
  identifier = %q
  org_id = %q
}
`, id, fixtures.Org)
		},
		Verifiers: contractv1.DataSourceVerifierDefinition{VerifyRead: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(address, "id", id),
			resource.TestCheckResourceAttr(address, "name", "external_"+id),
			resource.TestCheckResourceAttr(address, "org_id", fixtures.Org),
			fixtures.inspect,
		)},
	}}
	suite.RunScenarios(t)
}

// projectDataSourceFixtures is scoped to one acceptance run. Setup is a contractv1
// PreRun hook, so the destructive-test gate runs before any API calls.
type projectDataSourceFixtures struct {
	Org, Project string
	suite        *testing.T
	run          string
	file         *os.File
	pause        time.Duration
	mu           sync.Mutex
	owned        map[string]bool
}

func (p *projectDataSourceFixtures) setup(t *testing.T) error {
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
	p.owned = make(map[string]bool)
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
		for _, kind := range []string{"project", "organization"} {
			if p.owned[kind] {
				if err := p.deleteFixture(kind); err != nil {
					t.Errorf("clean up %s: %v", kind, err)
				}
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

func (p *projectDataSourceFixtures) record(event, kind, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch event {
	case "created":
		p.owned[kind] = true
	case "deleted":
		delete(p.owned, kind)
	}
	p.suite.Logf("%s %s %s (org=%s project=%s)", event, kind, id, p.Org, p.Project)
	if p.file == nil {
		return nil
	}
	err := json.NewEncoder(p.file).Encode(map[string]string{
		"time": time.Now().Format(time.RFC3339Nano), "run": p.run, "suite": p.suite.Name(),
		"account": os.Getenv("HARNESS_ACCOUNT_ID"), "org": p.Org, "project": p.Project,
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

// createExternal seeds a target and, for projects, its parent before Terraform
// sees the configuration. Only successful creates become cleanup candidates.
func (p *projectDataSourceFixtures) createExternal() error {
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	name := p.Org
	if err := p.record("creating", "organization", p.Org); err != nil {
		return err
	}
	_, _, err := c.OrganizationApi.PostOrganization(ctx, nextgen.OrganizationRequest{Organization: &nextgen.Organization{Identifier: p.Org, Name: name}}, c.AccountId)
	if err != nil {
		p.record("create_failed", "organization", p.Org)
		return err
	}
	if err := p.record("created", "organization", p.Org); err != nil {
		return err
	}
	if err := p.record("creating", "project", p.Project); err != nil {
		return err
	}
	_, _, err = c.ProjectApi.PostProject(ctx, nextgen.ProjectRequest{Project: &nextgen.Project{Identifier: p.Project, OrgIdentifier: p.Org, Name: "external_" + p.Project}}, c.AccountId, &nextgen.ProjectApiPostProjectOpts{OrgIdentifier: optional.NewString(p.Org)})
	if err != nil {
		p.record("create_failed", "project", p.Project)
		return err
	}
	return p.record("created", "project", p.Project)
}

func (p *projectDataSourceFixtures) deleteFixture(kind string) error {
	if !p.owned[kind] {
		return fmt.Errorf("fixture does not own %s", kind)
	}
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	id := p.Org
	var resp *http.Response
	var err error
	if kind == "project" {
		id = p.Project
		_, resp, err = c.ProjectApi.DeleteProject(ctx, id, c.AccountId, &nextgen.ProjectApiDeleteProjectOpts{OrgIdentifier: optional.NewString(p.Org)})
	} else {
		var result nextgen.ResponseDtoBoolean
		result, resp, err = c.OrganizationApi.DeleteOrganization(ctx, id, c.AccountId, nil)
		if err == nil && !result.Data {
			err = fmt.Errorf("organization %s was not deleted", id)
		}
	}
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		p.record("cleanup_failed", kind, id)
		return err
	}
	return p.record("deleted", kind, id)
}

// testCase instruments only this run's provider factory, including parent
// resources created by HCL. The shared provider and its schemas stay unchanged.
func (p *projectDataSourceFixtures) testCase(t *testing.T) resource.TestCase {
	tc := acctest.GetNewResourceTestCase(t)
	tc.ProviderFactories = map[string]func() (*schema.Provider, error){
		"harness": func() (*schema.Provider, error) {
			provider, err := acctest.ProviderFactories["harness"]()
			if err != nil {
				return nil, err
			}
			for _, kind := range []string{"organization", "project"} {
				r := provider.ResourcesMap["harness_platform_"+kind]
				create, remove := r.CreateContext, r.DeleteContext
				r.CreateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
					id := d.Get("identifier").(string)
					if id == "" || (kind == "organization" && id != p.Org) || (kind == "project" && (id != p.Project || d.Get("org_id") != p.Org)) {
						return diag.Errorf("unexpected %s fixture %q", kind, id)
					}
					if err := p.record("creating", kind, id); err != nil {
						return diag.FromErr(err)
					}
					diags := create(ctx, d, meta)
					if diags.HasError() {
						p.record("apply_failed", kind, id)
					} else {
						p.record("created", kind, id)
					}
					return diags
				}
				r.DeleteContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
					id := d.Id()
					diags := remove(ctx, d, meta)
					if diags.HasError() {
						p.record("cleanup_failed", kind, id)
					} else {
						p.record("deleted", kind, id)
					}
					return diags
				}
			}
			return provider, nil
		},
	}
	return tc
}

// inspect is a final state check before Terraform destroys the fixtures.
func (p *projectDataSourceFixtures) inspect(_ *terraform.State) error {
	if p.pause > 0 {
		p.suite.Logf("Inspect org=%s project=%s in Harness for %s before cleanup", p.Org, p.Project, p.pause)
		if deadline, ok := p.suite.Deadline(); ok && time.Until(deadline) < p.pause+30*time.Second {
			return fmt.Errorf("inspection would exceed test timeout, increase -timeout")
		}
		time.Sleep(p.pause)
	}
	return nil
}
