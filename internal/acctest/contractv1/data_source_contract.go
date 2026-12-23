package contractv1

import (
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

const (
	/*
	 Verify that Terraform can retrieve an existing remote object through a data source.
	 Must check:
	   - A remote object exists before the data source is read.
	   - Terraform successfully reads the data source using valid lookup inputs.
	   - Terraform state contains the expected ID and computed attributes.
	   - Computed values match the actual remote object.
	   - Reading the data source does not modify the remote object.
	*/
	TestReadDataSource TestName = "ReadDataSourceTest"

	/*
	 Verify that subsequent refreshes reconstruct the data source state correctly after an external modification.
	 Must check:
	   - The initial data source read succeeds.
	   - ExternalAction changes remote values and confirms convergence before refresh.
	   - A subsequent refresh reads the updated remote values with unchanged HCL.
	   - The ID remains stable when the lookup identity is unchanged.
	   - Computed attributes reflect the current remote values.
	*/
	TestRefreshDataSource TestName = "RefreshDataSourceTest"

	/*
	 Verify the documented behavior when the requested remote object does not exist.
	 Must check:
	   - Lookup inputs are syntactically valid but identify a missing object.
	   - The provider returns the expected not-found diagnostic.
	   - Terraform does not report a successful read of a nonexistent object.
	   - Unrelated API or configuration errors do not cause the test to pass.
	*/
	TestNonExistentDataSource TestName = "NonExistentDataSourceTest"

	/*
	 Verify that invalid data source configurations are rejected.
	 Must check:
	   - Required lookup attributes are validated.
	   - Invalid values or combinations are rejected where applicable.
	   - Terraform returns the expected configuration diagnostic.
	   - Unrelated errors do not cause the test to pass.
	*/
	TestInvalidConfigurationDataSource TestName = "InvalidConfigurationDataSourceTest"

	/*
	 Verify that changes made outside Terraform are reflected in data source state.
	 Must check:
	   - The initial read returns the expected remote values.
	   - An external operation modifies the remote object.
	   - A subsequent read returns the updated computed attributes.
	   - The ID remains stable if the lookup identity is unchanged.
	   - Terraform does not attempt to restore the original remote values.
	*/
	TestExternalUpdateDataSource TestName = "ExternalUpdateDataSourceTest"

	/*
	 Verify that changing lookup inputs retrieves the correct remote object.
	 Must check:
	   - The initial configuration retrieves the first remote object.
	   - Updated HCL identifies a different existing remote object.
	   - The subsequent read returns the second object's expected ID and attributes.
	   - Values from the first object are not incorrectly retained.
	   - Neither remote object is modified by the data source read.
	*/
	TestChangedInputDataSource TestName = "ChangedInputDataSourceTest"

	/*
	 Verify that repeated reads of unchanged remote data produce consistent state.
	 Must check:
	   - The initial data source read succeeds.
	   - Repeated reads using identical HCL return equivalent state.
	   - The ID and stable computed attributes remain unchanged.
	   - A subsequent plan has no unexpected changes.
	   - Repeated reads do not modify the remote object.
	*/
	TestIdempotencyDataSource TestName = "IdempotencyDataSourceTest"
)

// DataSourceTestOrder defines the execution order for all data source acceptance scenarios.
var DataSourceTestOrder = []TestName{
	TestReadDataSource,
	TestRefreshDataSource,
	TestNonExistentDataSource,
	TestInvalidConfigurationDataSource,
	TestExternalUpdateDataSource,
	TestChangedInputDataSource,
	TestIdempotencyDataSource,
}

// DataSourceVerifierDefinition holds Terraform-state check functions.
// Callbacks may also query the Harness API directly for independent verification.
// Each verifier checks the outcome of its corresponding acceptance scenario.
type DataSourceVerifierDefinition struct {
	VerifyRead           resource.TestCheckFunc
	VerifyRefreshed      resource.TestCheckFunc
	VerifyExternalUpdate resource.TestCheckFunc
	VerifyChangedInput   resource.TestCheckFunc
	VerifyIdempotency    resource.TestCheckFunc
}

// DataSourceContractDefinition declares exactly one data source acceptance scenario.
// Supported=false requires a non-empty UnsupportedReason. Supported tests must supply
// the callbacks relevant to their scenario.
// The scenario comments describe verification responsibilities; the runner does not
// automatically enforce every remote-state assertion.
type DataSourceContractDefinition struct {
	TestName          TestName
	Supported         bool
	UnsupportedReason string
	Description       string

	// GetTerraformConfig returns the initial Terraform configuration.
	GetTerraformConfig func() string
	// GetUpdatedTerraformConfig returns HCL with changed lookup inputs.
	GetUpdatedTerraformConfig func() string
	Verifiers                 DataSourceVerifierDefinition

	// PreTest prepares remote fixtures or arranges an expected API failure.
	PreTest func() error
	// PostTest cleans up test fixtures, including partially completed setup.
	PostTest func() error
	// ExternalAction modifies the remote object outside Terraform between reads and waits for convergence.
	ExternalAction func() error
	// ExpectError matches the expected diagnostic in a negative test scenario.
	ExpectError *regexp.Regexp
	// PreTestDelay is an optional pause after setup and before the test starts,
	// allowing remote state to settle before Terraform reads it.
	PreTestDelay time.Duration
	// PostTestDelay is an optional pause after test cleanup completes and before
	// the next scenario starts, allowing remote cleanup to settle.
	PostTestDelay time.Duration
}

// DataSourceAccTestContractV1 is the top-level contract a data source test file fills in.
type DataSourceAccTestContractV1 struct {
	// CustomTests are optional and run after the standard scenarios.
	CustomTests []CustomTest
	Definitions []DataSourceContractDefinition
	// GetSerializerKey identifies tests that must not operate concurrently on shared fixtures.
	GetSerializerKey func() string
	// GetRequiredEnv returns the environment variables required to run the suite.
	GetRequiredEnv func() []string
	// TestCase constructs the Terraform SDK acceptance test case for each scenario.
	TestCase      func(*testing.T) resource.TestCase
	DebugSettings DebugSettings
	// PreRun is called once before all test definitions run to prepare shared fixtures.
	PreRun func(*testing.T) error
	// PostRun is called once after the suite to clean up shared remote fixtures,
	// including partially completed PreRun setup.
	PostRun func(*testing.T) error
}

// Definition looks up a data source acceptance scenario by name.
func (c DataSourceAccTestContractV1) Definition(name TestName) (DataSourceContractDefinition, bool) {
	for _, d := range c.Definitions {
		if d.TestName == name {
			return d, true
		}
	}
	return DataSourceContractDefinition{}, false
}

// Run validates and executes all declared data source acceptance scenarios.
func (c DataSourceAccTestContractV1) Run(t *testing.T) {
	t.Helper()
	if err := c.Validate(); err != nil {
		t.Fatalf("invalid data source acceptance contract: %v", err)
	}
	c.run(t, DataSourceTestOrder)
}

// RunScenarios validates and runs just the explicitly declared cases, in order.
// Run continues to require a complete v1 matrix for existing consumers.
func (c DataSourceAccTestContractV1) RunScenarios(t *testing.T) {
	t.Helper()
	if err := c.validate(false); err != nil {
		t.Fatalf("invalid acceptance scenarios: %v", err)
	}
	var order []TestName
	for _, d := range c.Definitions {
		order = append(order, d.TestName)
	}
	c.run(t, order)
}
