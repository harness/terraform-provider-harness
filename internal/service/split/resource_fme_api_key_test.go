package split_test

import (
	"fmt"
	"testing"

	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/stretchr/testify/require"
)

// TestAccResourceFMEApiKey_basic creates a real server-side API key in Split (destroyed at end of test).
func TestAccResourceFMEApiKey_basic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FME API key acceptance test in short mode")
	}
	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(6))
	envName := "tf" + testAccFMEAlphanum(10)
	keyName := "tf_acc_key_" + testAccFMEAlphanum(8)
	res := "harness_fme_api_key.test"
	var environmentID string

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceFMEApiKey(id, envName, keyName, "server_side"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", keyName),
					resource.TestCheckResourceAttr(res, "api_key_type", "server_side"),
					resource.TestCheckResourceAttrSet(res, "key_id"),
					resource.TestCheckResourceAttrSet(res, "api_key"),
					testAccFMECaptureAttr(res, "environment_id", &environmentID),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       fmeImportStateIDApiKey(res),
				ImportStateVerifyIgnore: []string{"api_key"},
			},
			{
				Config: testAccResourceFMEApiKeyPrereqs(id, envName),
				Check:  testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
			},
		},
	})
}

func testAccResourceFMEApiKeyPrereqs(id, envName string) string {
	return fmt.Sprintf(`
	resource "harness_platform_organization" "test" {
		identifier = "%[1]s"
		name       = "%[1]s"
	}

	resource "harness_platform_project" "test" {
		identifier = "%[1]s"
		org_id     = harness_platform_organization.test.id
		name       = "%[1]s"
	}

	resource "harness_fme_environment" "test" {
		org_id     = harness_platform_organization.test.id
		project_id = harness_platform_project.test.id
		name       = "%[2]s"
	}
	`, id, envName)
}

func testAccResourceFMEApiKey(id, envName, keyName, apiKeyType string) string {
	return testAccResourceFMEApiKeyPrereqs(id, envName) + fmt.Sprintf(`
	resource "harness_fme_api_key" "test" {
		org_id         = harness_platform_organization.test.id
		project_id     = harness_platform_project.test.id
		name           = "%[1]s"
		api_key_type   = "%[2]s"
		environment_id = harness_fme_environment.test.environment_id
		depends_on     = [harness_fme_environment.test]
	}
	`, keyName, apiKeyType)
}

// TestAccResourceFMEApiKey_destroyedOutOfBand verifies that refresh notices an API-side delete and apply recreates the key.
func TestAccResourceFMEApiKey_destroyedOutOfBand(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FME API key drift acceptance test in short mode")
	}
	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(6))
	envName := "tf" + testAccFMEAlphanum(10)
	keyName := "tf_drift_key_" + testAccFMEAlphanum(8)
	res := "harness_fme_api_key.test"
	cfg := testAccResourceFMEApiKey(id, envName, keyName, "server_side")
	var environmentID string

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", keyName),
					resource.TestCheckResourceAttrSet(res, "api_key"),
					testAccFMECaptureAttr(res, "environment_id", &environmentID),
				),
			},
			{
				PreConfig: func() {
					acctest.TestAccConfigureProvider()
					require.NotEmpty(t, environmentID)
					require.NoError(t, fmeDeleteAPIKeyOutOfBand(id, id, environmentID, keyName))
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", keyName),
					resource.TestCheckResourceAttrSet(res, "api_key"),
				),
			},
			{
				Config: testAccResourceFMEApiKeyPrereqs(id, envName),
				Check:  testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
			},
		},
	})
}

// TestAccResourceFMEApiKey_clientSide exercises client_side key create, import, and destroy.
func TestAccResourceFMEApiKey_clientSide(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FME API key acceptance test in short mode")
	}
	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(6))
	envName := "tf" + testAccFMEAlphanum(10)
	keyName := "tf_acc_cs_key_" + testAccFMEAlphanum(8)
	res := "harness_fme_api_key.test"
	var environmentID string

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:      testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceFMEApiKey(id, envName, keyName, "client_side"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", keyName),
					resource.TestCheckResourceAttr(res, "api_key_type", "client_side"),
					resource.TestCheckResourceAttrSet(res, "key_id"),
					resource.TestCheckResourceAttrSet(res, "api_key"),
					testAccFMECaptureAttr(res, "environment_id", &environmentID),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       fmeImportStateIDApiKey(res),
				ImportStateVerifyIgnore: []string{"api_key"},
			},
			{
				Config: testAccResourceFMEApiKeyPrereqs(id, envName),
				Check:  testAccFMEAPIKeyCheckDestroy(id, id, &environmentID, keyName),
			},
		},
	})
}
