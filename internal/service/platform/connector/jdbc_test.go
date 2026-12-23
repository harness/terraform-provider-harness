package connector_test

import (
	"fmt"
	"testing"

	"github.com/harness/harness-go-sdk/harness/utils"
	"github.com/harness/terraform-provider-harness/internal/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

func TestAccResourceConnectorJDBC(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBC(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.username", "admin"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.password_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "UsernamePassword"),
				),
			},
			{
				Config: testAccResourceConnectorJDBC(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.username", "admin"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.password_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "UsernamePassword"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccResourceConnectorJDBCDefaultAuth(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCDefaultAuth(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.username", "admin"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.password_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "UsernamePassword"),
				),
			},
			{
				Config: testAccResourceConnectorJDBCDefaultAuth(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.username", "admin"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.username_password.0.password_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "UsernamePassword"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccResourceConnectorJDBCServiceAccountAuth(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCServiceAccountAuth(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.service_account.0.token_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "ServiceAccount"),
				),
			},
			{
				Config: testAccResourceConnectorJDBCServiceAccountAuth(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:sqlserver://1.2.3;trustServerCertificate=true"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.service_account.0.token_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "ServiceAccount"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccResourceConnectorJDBC(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_secret_text" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "secret"
	}

	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:sqlserver://1.2.3;trustServerCertificate=true"
		delegate_selectors = ["harness-delegate"]
		credentials {
			auth_type = "UsernamePassword"
			username_password {
				username = "admin"
				password_ref = "account.${harness_platform_secret_text.test.id}"
			}
		}
		depends_on = [harness_platform_secret_text.test]
	}
`, id, name)
}

func testAccResourceConnectorJDBCDefaultAuth(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_secret_text" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "secret"
	}

	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:sqlserver://1.2.3;trustServerCertificate=true"
		delegate_selectors = ["harness-delegate"]
		credentials {
			username_password {
				username = "admin"
				password_ref = "account.${harness_platform_secret_text.test.id}"
			}
		}
		depends_on = [harness_platform_secret_text.test]
	}
`, id, name)
}

func testAccResourceConnectorJDBCServiceAccountAuth(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_secret_text" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "secret"
	}

	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:sqlserver://1.2.3;trustServerCertificate=true"
		delegate_selectors = ["harness-delegate"]
		credentials {
			auth_type = "ServiceAccount"
			service_account {
				token_ref = "account.${harness_platform_secret_text.test.id}"
			}
		}
		depends_on = [harness_platform_secret_text.test]
	}
`, id, name)
}

func TestAccResourceConnectorJDBCKeyPairAuth(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCKeyPairAuth(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:snowflake://account.snowflakecomputing.com?warehouse=warehouse_name&db=db_name&schema=schema_name"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.username", "snowflake_user"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.private_key_file_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.private_key_passphrase_ref", fmt.Sprintf("account.%s_passphrase", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "KeyPair"),
				),
			},
			{
				Config: testAccResourceConnectorJDBCKeyPairAuth(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:snowflake://account.snowflakecomputing.com?warehouse=warehouse_name&db=db_name&schema=schema_name"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.username", "snowflake_user"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.private_key_file_ref", fmt.Sprintf("account.%s", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.key_pair.0.private_key_passphrase_ref", fmt.Sprintf("account.%s_passphrase", id)),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "KeyPair"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccResourceConnectorJDBCInheritFromDelegateAuth(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCInheritFromDelegateAuth(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:postgresql://cloudsql-proxy:5432/mydb"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "InheritFromDelegate"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.inherit_from_delegate.0.username", "db_user"),
				),
			},
			{
				Config: testAccResourceConnectorJDBCInheritFromDelegateAuth(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:postgresql://cloudsql-proxy:5432/mydb"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "InheritFromDelegate"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.inherit_from_delegate.0.username", "db_user"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccResourceConnectorJDBCInheritFromDelegateAuth(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:postgresql://cloudsql-proxy:5432/mydb"
		delegate_selectors = ["harness-delegate"]
		credentials {
			auth_type = "InheritFromDelegate"
			inherit_from_delegate {
				username = "db_user"
			}
		}
	}
`, id, name)
}

func TestAccResourceConnectorJDBCOidcAuth(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	updatedName := fmt.Sprintf("%s_updated", name)
	resourceName := "harness_platform_connector_jdbc.test"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCOidcAuth(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:postgresql://cloudsql-proxy:5432/mydb"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "Oidc"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.provider_type", "Gcp"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.project_number", "145904791365"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.workload_pool_id", "harness-identity-pool"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.provider_id", "harness-oidc-provider"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.service_account_email", "db-sa@project.iam.gserviceaccount.com"),
				),
			},
			{
				Config: testAccResourceConnectorJDBCOidcAuth(id, updatedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "identifier", id),
					resource.TestCheckResourceAttr(resourceName, "name", updatedName),
					resource.TestCheckResourceAttr(resourceName, "description", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:postgresql://cloudsql-proxy:5432/mydb"),
					resource.TestCheckResourceAttr(resourceName, "delegate_selectors.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.auth_type", "Oidc"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.provider_type", "Gcp"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.project_number", "145904791365"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.workload_pool_id", "harness-identity-pool"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.provider_id", "harness-oidc-provider"),
					resource.TestCheckResourceAttr(resourceName, "credentials.0.oidc.0.gcp_oidc.0.service_account_email", "db-sa@project.iam.gserviceaccount.com"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccResourceConnectorJDBCOidcAuth(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:postgresql://cloudsql-proxy:5432/mydb"
		delegate_selectors = ["harness-delegate"]
		credentials {
			auth_type = "Oidc"
			oidc {
				provider_type = "Gcp"
				gcp_oidc {
					project_number = "145904791365"
					workload_pool_id = "harness-identity-pool"
					provider_id = "harness-oidc-provider"
					service_account_email = "db-sa@project.iam.gserviceaccount.com"
				}
			}
		}
	}
`, id, name)
}

func testAccResourceConnectorJDBCKeyPairAuth(id string, name string) string {
	return fmt.Sprintf(`
	resource "harness_platform_secret_text" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "secret"
	}

	resource "harness_platform_secret_text" "passphrase" {
		identifier = "%[1]s_passphrase"
		name = "%[2]s_passphrase"
		description = "test passphrase"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "passphrase"
	}

	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:snowflake://account.snowflakecomputing.com?warehouse=warehouse_name&db=db_name&schema=schema_name"
		delegate_selectors = ["harness-delegate"]
		credentials {
			auth_type = "KeyPair"
			key_pair {
				username = "snowflake_user"
				private_key_file_ref = "account.${harness_platform_secret_text.test.id}"
				private_key_passphrase_ref = "account.${harness_platform_secret_text.passphrase.id}"
			}
		}
		depends_on = [harness_platform_secret_text.test, harness_platform_secret_text.passphrase]
	}
`, id, name)
}

func TestAccResourceConnectorJDBCInputs(t *testing.T) {

	id := fmt.Sprintf("%s_%s", t.Name(), utils.RandStringBytes(5))
	name := id
	resourceName := "harness_platform_connector_jdbc.test"
	url := "jdbc:postgresql://<+dbInstanceInputs.host>:5432/<+dbInstanceInputs.dbname>"

	resource.UnitTest(t, resource.TestCase{
		PreCheck:          func() { acctest.TestAccPreCheck(t) },
		ProviderFactories: acctest.ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {},
		},
		CheckDestroy: testAccConnectorDestroy(resourceName),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceConnectorJDBCInputs(id, name, "postgres"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "url", url),
					resource.TestCheckResourceAttr(resourceName, "inputs.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "inputs.*", map[string]string{
						"name":    "host",
						"default": "",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "inputs.*", map[string]string{
						"name":    "dbname",
						"default": "postgres",
					}),
				),
			},
			{
				Config: testAccResourceConnectorJDBCInputs(id, name, "orders"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "inputs.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "inputs.*", map[string]string{
						"name":    "dbname",
						"default": "orders",
					}),
				),
			},
			{
				// Removing every inputs block (and the placeholders that used them)
				// must clear the inputs stored on the connector.
				Config: testAccResourceConnectorJDBCWithoutInputs(id, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", id),
					resource.TestCheckResourceAttr(resourceName, "url", "jdbc:postgresql://localhost:5432/postgres"),
					resource.TestCheckResourceAttr(resourceName, "inputs.#", "0"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccResourceConnectorJDBCWithoutInputs(id string, name string) string {
	return fmt.Sprintf(`
		resource "harness_platform_secret_text" "test" {
			identifier = "%[1]s"
			name = "%[2]s"
			description = "test"
			tags = ["foo:bar"]

			secret_manager_identifier = "harnessSecretManager"
			value_type = "Inline"
			value = "secret"
		}

		resource "harness_platform_connector_jdbc" "test" {
			identifier = "%[1]s"
			name = "%[2]s"
			description = "test"
			tags = ["foo:bar"]

			url = "jdbc:postgresql://localhost:5432/postgres"
			delegate_selectors = ["harness-delegate"]
			credentials {
				username_password {
					username = "admin"
					password_ref = "account.${harness_platform_secret_text.test.id}"
				}
			}
			depends_on = [harness_platform_secret_text.test]
		}
	`, id, name)
}

func testAccResourceConnectorJDBCInputs(id string, name string, dbnameDefault string) string {
	return fmt.Sprintf(`
	resource "harness_platform_secret_text" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		secret_manager_identifier = "harnessSecretManager"
		value_type = "Inline"
		value = "secret"
	}

	resource "harness_platform_connector_jdbc" "test" {
		identifier = "%[1]s"
		name = "%[2]s"
		description = "test"
		tags = ["foo:bar"]

		url = "jdbc:postgresql://<+dbInstanceInputs.host>:5432/<+dbInstanceInputs.dbname>"
		delegate_selectors = ["harness-delegate"]
		inputs {
			name = "host"
		}
		inputs {
			name    = "dbname"
			default = "%[3]s"
		}
		credentials {
			username_password {
				username = "admin"
				password_ref = "account.${harness_platform_secret_text.test.id}"
			}
		}
		depends_on = [harness_platform_secret_text.test]
	}
`, id, name, dbnameDefault)
}
