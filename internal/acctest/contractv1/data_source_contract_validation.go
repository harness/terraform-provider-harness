package contractv1

import (
	"fmt"
	"strings"
)

func (c DataSourceAccTestContractV1) Validate() error { return c.validate(true) }

func (c DataSourceAccTestContractV1) validate(full bool) error {
	if !full && len(c.Definitions) == 0 && len(c.CustomTests) == 0 {
		return fmt.Errorf("at least one scenario is required")
	}
	if c.GetSerializerKey == nil || c.GetRequiredEnv == nil || c.TestCase == nil {
		return fmt.Errorf("GetSerializerKey, GetRequiredEnv and TestCase are required")
	}
	known, seen := map[TestName]bool{}, map[TestName]bool{}
	for _, n := range DataSourceTestOrder {
		known[n] = true
	}
	for _, d := range c.Definitions {
		if !known[d.TestName] || seen[d.TestName] {
			return fmt.Errorf("unknown or duplicate test %q", d.TestName)
		}
		seen[d.TestName] = true
		if !d.Supported {
			if strings.TrimSpace(d.UnsupportedReason) == "" {
				return fmt.Errorf("%s: UnsupportedReason required", d.TestName)
			}
			continue
		}
		if err := d.validateSupported(); err != nil {
			return err
		}
	}
	if err := validateCustomTests(c.CustomTests, known); err != nil {
		return err
	}
	for _, test := range c.CustomTests {
		known[test.Name] = true
	}
	for _, n := range c.DebugSettings.RunOnlyTests {
		if !known[n] {
			return fmt.Errorf("unknown debug test %q", n)
		}
	}
	if !full {
		return nil
	}
	for _, n := range DataSourceTestOrder {
		if !seen[n] {
			return fmt.Errorf("missing declaration for %q", n)
		}
	}
	return nil
}

func (d DataSourceContractDefinition) validateSupported() error {
	require := func(ok bool, field string) error {
		if !ok {
			return fmt.Errorf("%s: %s required", d.TestName, field)
		}
		return nil
	}
	if err := require(d.GetTerraformConfig != nil, "GetTerraformConfig"); err != nil {
		return err
	}
	if d.PreTestDelay < 0 || d.PostTestDelay < 0 {
		return fmt.Errorf("%s: delays must be nonnegative", d.TestName)
	}
	v := d.Verifiers
	switch d.TestName {
	case TestNonExistentDataSource, TestInvalidConfigurationDataSource:
		return require(d.ExpectError != nil, "ExpectError")
	}
	if err := require(v.VerifyRead != nil, "Verifiers.VerifyRead"); err != nil {
		return err
	}
	switch d.TestName {
	case TestReadDataSource:
		return nil
	case TestRefreshDataSource:
		if err := require(d.ExternalAction != nil, "ExternalAction"); err != nil {
			return err
		}
		return require(v.VerifyRefreshed != nil, "Verifiers.VerifyRefreshed")
	case TestExternalUpdateDataSource:
		if err := require(d.ExternalAction != nil, "ExternalAction"); err != nil {
			return err
		}
		return require(v.VerifyExternalUpdate != nil, "Verifiers.VerifyExternalUpdate")
	case TestChangedInputDataSource:
		if err := require(d.GetUpdatedTerraformConfig != nil, "GetUpdatedTerraformConfig"); err != nil {
			return err
		}
		return require(v.VerifyChangedInput != nil, "Verifiers.VerifyChangedInput")
	case TestIdempotencyDataSource:
		return require(v.VerifyIdempotency != nil, "Verifiers.VerifyIdempotency")
	default:
		return fmt.Errorf("unknown data source test %q", d.TestName)
	}
}
