package contractv1

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// CustomTest adds a named SDK scenario without extending the standard matrix.
// Configure receives the suite's fresh TestCase after prerequisites and PreRun.
// Set Steps and any case-specific checks here. Use t.Cleanup for extra fixtures.
// Run appends custom tests to the full matrix. RunScenarios also accepts a
// custom-only suite. Both honor the suite's serialization and debug selection.
type CustomTest struct {
	Name      TestName
	Configure func(t *testing.T, tc *resource.TestCase)
}

func validateCustomTests(tests []CustomTest, reserved map[TestName]bool) error {
	seen := make(map[TestName]bool, len(tests))
	for _, test := range tests {
		if strings.TrimSpace(string(test.Name)) == "" {
			return fmt.Errorf("custom test name is required")
		}
		if reserved[test.Name] || seen[test.Name] {
			return fmt.Errorf("duplicate or reserved custom test %q", test.Name)
		}
		if test.Configure == nil {
			return fmt.Errorf("%s: custom test Configure is required", test.Name)
		}
		seen[test.Name] = true
	}
	return nil
}

func runCustomTests(t *testing.T, tests []CustomTest, only map[TestName]bool, factory func(*testing.T) resource.TestCase) {
	t.Helper()
	for _, test := range tests {
		if len(only) > 0 && !only[test.Name] {
			continue
		}
		t.Run(string(test.Name), func(t *testing.T) {
			tc := factory(t)
			test.Configure(t, &tc)
			if len(tc.Steps) == 0 {
				t.Fatal("custom test must supply at least one Terraform step")
			}
			resource.Test(t, tc)
		})
	}
}
