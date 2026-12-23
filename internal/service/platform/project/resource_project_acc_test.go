/*
Harness Project — Terraform Resource Acceptance Tests (harness_platform_project)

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

	go test ./internal/service/platform/project/resource_project_acc_test.go -v -count=1 -timeout=30m

# Acceptance tests

	TestAccResourceProject
	  Create the project, update its name and import it using org_id/identifier.
	  Compare the imported state with the updated state before destruction.
	TestAccResourceProject_DeleteUnderlyingResource
	  Delete the managed project through the Harness API. Verify that planning
	  the unchanged configuration proposes recreation.
	TestAccResourceProject_AutoImportExternallyCreated
	  Create the parent organization and project through the API. Expect
	  diff_if_exists to report the name change. Apply auto_import_if_exists,
	  verify the parent, color, name, description and tags in state and Harness,
	  then check for an empty plan and verify deletion.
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
	"regexp"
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

func requiredProjectEnv() []string { return []string{"HARNESS_ACCOUNT_ID", "HARNESS_PLATFORM_API_KEY"} }

func projectContract(fixtures *projectResourceFixtures) contractv1.ResourceAccTestContractV1 {
	return contractv1.ResourceAccTestContractV1{
		GetSerializerKey: func() string { return "project" },
		GetRequiredEnv:   requiredProjectEnv,
		PreRun:           fixtures.setup,
		TestCase:         fixtures.testCase,
	}
}

const projectAddress = "harness_platform_project.test"

func checkProject(id, name string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(projectAddress, "id", id),
		resource.TestCheckResourceAttr(projectAddress, "name", name),
	)
}

// Migrated from pre-framework resource_project_test.go::TestAccResourceProject
// to resource_project_acc_test.go::TestAccResourceProject/LifecycleWithImport.
func TestAccResourceProject(t *testing.T) {
	name := t.Name()
	id := name + "_" + utils.RandStringBytes(5)
	updated := name + "_updated"
	fixtures := &projectResourceFixtures{Org: "parent_" + id, Project: id}
	suite := projectContract(fixtures)
	importID := fixtures.Org + "/" + id
	suite.Definitions = []contractv1.ContractDefinition{{
		TestName:                  contractv1.TestLifecycleWithImport,
		Supported:                 true,
		ResourceName:              projectAddress,
		GetTerraformConfig:        func() string { return testAccResourceProject(fixtures.Org, id, name) },
		GetUpdatedTerraformConfig: func() string { return testAccResourceProject(fixtures.Org, id, updated) },
		GetImportID:               func() string { return importID },
		Verifiers: contractv1.VerifierDefinition{
			VerifyCreated: checkProject(id, name),
			VerifyUpdated: resource.ComposeTestCheckFunc(checkProject(id, updated), func(state *terraform.State) error {
				actual, err := acctest.OrgResourceImportStateIdFunc(projectAddress)(state)
				if err != nil {
					return err
				}
				if actual != importID {
					return fmt.Errorf("expected import ID %q, got %q", importID, actual)
				}
				return nil
			}, fixtures.inspect),
			VerifyDeleted: testAccProjectDestroy(fixtures.Org, id),
		},
	}}
	suite.RunScenarios(t)
}

// Migrated from pre-framework resource_project_test.go::TestAccResourceProject_DeleteUnderlyingResource
// to resource_project_acc_test.go::TestAccResourceProject_DeleteUnderlyingResource/PlanAfterExternalDelete.
func TestAccResourceProject_DeleteUnderlyingResource(t *testing.T) {
	id := t.Name() + "_" + utils.RandStringBytes(5)
	fixtures := &projectResourceFixtures{Org: "parent_" + id, Project: id}
	suite := projectContract(fixtures)
	suite.Definitions = []contractv1.ContractDefinition{{
		TestName:           contractv1.TestPlanAfterExternalDelete,
		Supported:          true,
		GetTerraformConfig: func() string { return testAccResourceProject(fixtures.Org, id, id) },
		ExternalAction:     func() error { return fixtures.deleteFixture("project", false) },
		Verifiers: contractv1.VerifierDefinition{
			VerifyCreated: resource.ComposeTestCheckFunc(checkProject(id, id), fixtures.inspect),
			VerifyDeleted: testAccProjectDestroy(fixtures.Org, id),
		},
	}}
	suite.RunScenarios(t)
}

func TestAccResourceProject_AutoImportExternallyCreated(t *testing.T) {
	id := "hsf193_" + utils.RandStringBytes(12)
	orgID := "parent_" + id
	name := "managed_" + id
	fixtures := &projectResourceFixtures{Org: orgID, Project: id}
	suite := projectContract(fixtures)
	suite.Definitions = []contractv1.ContractDefinition{{
		TestName:       contractv1.TestAutoImportResource,
		Supported:      true,
		ExternalAction: fixtures.createExternal,
		GetTerraformConfig: func() string {
			return fmt.Sprintf(`
resource "harness_platform_project" "test" {
 identifier = "%[1]s"
 name = "%[2]s"
 org_id = "%[3]s"
 color = "#0063F7"
 description = "reconciled"
 tags = ["owner:platform"]
}
`, id, name, orgID)
		},
		ExpectError: regexp.MustCompile("(?s)diff_if_exists:.*external_" + id + ".*" + name),
		Verifiers: contractv1.VerifierDefinition{
			VerifyUpdated: resource.ComposeTestCheckFunc(
				checkProject(id, name),
				resource.TestCheckResourceAttr(projectAddress, "org_id", orgID),
				resource.TestCheckResourceAttr(projectAddress, "color", "#0063F7"),
				resource.TestCheckResourceAttr(projectAddress, "description", "reconciled"),
				resource.TestCheckResourceAttr(projectAddress, "tags.#", "1"),
				func(state *terraform.State) error {
					obj, err := testAccGetProject(projectAddress, state)
					if err != nil {
						return err
					}
					if obj == nil || obj.Identifier != id || obj.OrgIdentifier != orgID || obj.Color != "#0063F7" || obj.Name != name || obj.Description != "reconciled" || obj.Tags["owner"] != "platform" {
						return fmt.Errorf("external project %s did not reconcile", id)
					}
					return nil
				}, fixtures.inspect),
			VerifyDeleted: testAccProjectDestroy(orgID, id),
		},
	}}
	suite.RunScenarios(t)
}

func testAccGetProject(resourceName string, state *terraform.State) (*nextgen.Project, error) {
	r := acctest.TestAccGetResource(resourceName, state)
	if r == nil || r.Primary == nil {
		return nil, fmt.Errorf("missing state for %s", resourceName)
	}
	c, ctx := acctest.TestAccGetPlatformClientWithContext()
	id := r.Primary.ID
	orgId := r.Primary.Attributes["org_id"]

	resp, _, err := c.ProjectApi.GetProject(ctx, id, c.AccountId, &nextgen.ProjectApiGetProjectOpts{OrgIdentifier: optional.NewString(orgId)})
	if err != nil {
		return nil, err
	}

	if resp.Data == nil {
		return nil, fmt.Errorf("missing project response")
	}
	return resp.Data.Project, nil
}

// Terraform can already have dropped the state entry after external deletion.
func testAccProjectDestroy(orgID, id string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		c, ctx := acctest.TestAccGetPlatformClientWithContext()
		_, resp, err := c.ProjectApi.GetProject(ctx, id, c.AccountId, &nextgen.ProjectApiGetProjectOpts{OrgIdentifier: optional.NewString(orgID)})
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("project %s still exists", id)
	}
}

func testAccResourceProject(orgID, id, name string) string {
	return fmt.Sprintf(`
resource "harness_platform_organization" "test" {
  identifier = %[1]q
  name       = %[1]q
}

resource "harness_platform_project" "test" {
  identifier = %[2]q
  name       = %[3]q
  org_id     = harness_platform_organization.test.id
}
`, orgID, id, name)
}

// projectResourceFixtures is scoped to one acceptance run. Setup is a contractv1
// PreRun hook, so the destructive-test gate runs before any API calls.
type projectResourceFixtures struct {
	Org, Project string
	suite        *testing.T
	run          string
	file         *os.File
	pause        time.Duration
	mu           sync.Mutex
	owned        map[string]bool
}

func (p *projectResourceFixtures) setup(t *testing.T) error {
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
				if err := p.deleteFixture(kind, true); err != nil {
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

func (p *projectResourceFixtures) record(event, kind, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch event {
	case "created", "adopted":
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
func (p *projectResourceFixtures) createExternal() error {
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

// Only teardown tolerates a resource already removed by Terraform.
func (p *projectResourceFixtures) deleteFixture(kind string, cleanup bool) error {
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
	if err != nil && (!cleanup || resp == nil || resp.StatusCode != http.StatusNotFound) {
		p.record("cleanup_failed", kind, id)
		return err
	}
	return p.record("deleted", kind, id)
}

// testCase instruments only this run's provider factory, including parent
// resources created by HCL. The shared provider and its schemas stay unchanged.
func (p *projectResourceFixtures) testCase(t *testing.T) resource.TestCase {
	tc := acctest.GetNewResourceTestCase(t)
	tc.ProviderFactories = map[string]func() (*schema.Provider, error){
		"harness": func() (*schema.Provider, error) {
			provider, err := acctest.ProviderFactories["harness"]()
			if err != nil {
				return nil, err
			}
			for _, kind := range []string{"organization", "project"} {
				r := provider.ResourcesMap["harness_platform_"+kind]
				create, update, remove := r.CreateContext, r.UpdateContext, r.DeleteContext
				r.CreateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
					id := d.Get("identifier").(string)
					if id == "" || (kind == "organization" && id != p.Org) || (kind == "project" && (id != p.Project || d.Get("org_id") != p.Org)) {
						return diag.Errorf("unexpected %s fixture %q", kind, id)
					}
					p.mu.Lock()
					existing := p.owned[kind]
					p.mu.Unlock()
					before, after := "creating", "created"
					if existing {
						before, after = "adopting", "adopted"
					}
					if err := p.record(before, kind, id); err != nil {
						return diag.FromErr(err)
					}
					diags := create(ctx, d, meta)
					if diags.HasError() {
						after = "apply_failed"
					}
					p.record(after, kind, id)
					return diags
				}
				r.UpdateContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
					diags := update(ctx, d, meta)
					if !diags.HasError() {
						p.record("updated", kind, d.Id())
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
func (p *projectResourceFixtures) inspect(_ *terraform.State) error {
	if p.pause > 0 {
		p.suite.Logf("Inspect org=%s project=%s in Harness for %s before cleanup", p.Org, p.Project, p.pause)
		if deadline, ok := p.suite.Deadline(); ok && time.Until(deadline) < p.pause+30*time.Second {
			return fmt.Errorf("inspection would exceed test timeout, increase -timeout")
		}
		time.Sleep(p.pause)
	}
	return nil
}
