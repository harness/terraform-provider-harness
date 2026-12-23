package contractv1

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

func (c DataSourceAccTestContractV1) run(t *testing.T, order []TestName) {
	t.Helper()
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1")
	}
	if os.Getenv("HARNESS_ACC_ALLOW_DESTRUCTIVE") != "yes" {
		t.Skip("set HARNESS_ACC_ALLOW_DESTRUCTIVE=yes")
	}
	for _, k := range c.GetRequiredEnv() {
		if os.Getenv(k) == "" {
			t.Skipf("missing required environment variable %s", k)
		}
	}
	key := c.GetSerializerKey()
	if strings.TrimSpace(key) == "" {
		t.Fatal("GetSerializerKey returned an empty string")
	}
	v, _ := contractLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	t.Cleanup(mu.Unlock)
	if c.PostRun != nil {
		t.Cleanup(func() {
			if err := c.PostRun(t); err != nil {
				t.Errorf("PostRun: %v", err)
			}
		})
	}
	if c.PreRun != nil {
		if err := c.PreRun(t); err != nil {
			t.Fatalf("PreRun: %v", err)
		}
	}
	only := map[TestName]bool{}
	if os.Getenv("CI") == "" {
		for _, n := range c.DebugSettings.RunOnlyTests {
			only[n] = true
		}
	}
	for _, n := range order {
		if len(only) > 0 && !only[n] {
			continue
		}
		d, ok := c.Definition(n)
		if !ok {
			t.Fatalf("missing definition %s", n)
		}
		c.executeContractDefinition(t, d)
	}
	runCustomTests(t, c.CustomTests, only, c.TestCase)
}

func (c DataSourceAccTestContractV1) executeContractDefinition(t *testing.T, d DataSourceContractDefinition) {
	t.Helper()
	t.Run(string(d.TestName), func(t *testing.T) {
		if !d.Supported {
			t.Skip(d.UnsupportedReason)
		}
		t.Logf("[contractv1] START %s", d.TestName)
		t.Cleanup(func() { t.Logf("[contractv1] END %s", d.TestName) })
		if d.PostTestDelay > 0 {
			t.Cleanup(func() { time.Sleep(d.PostTestDelay) })
		}
		if d.PostTest != nil {
			t.Cleanup(func() {
				if err := d.PostTest(); err != nil {
					t.Errorf("PostTest: %v", err)
				}
			})
		}
		if d.PreTest != nil {
			if err := d.PreTest(); err != nil {
				t.Fatalf("PreTest: %v", err)
			}
		}
		if d.PreTestDelay > 0 {
			time.Sleep(d.PreTestDelay)
		}
		tc := c.TestCase(t)
		config := d.GetTerraformConfig()
		v := d.Verifiers
		initial := resource.TestStep{Config: config, Check: v.VerifyRead}
		switch d.TestName {
		case TestReadDataSource:
			tc.Steps = []resource.TestStep{initial}
		case TestRefreshDataSource:
			tc.Steps = []resource.TestStep{initial, {RefreshState: true, PreConfig: func() {
				if err := d.ExternalAction(); err != nil {
					t.Fatalf("ExternalAction: %v", err)
				}
			}, Check: v.VerifyRefreshed}}
		case TestNonExistentDataSource, TestInvalidConfigurationDataSource:
			tc.Steps = []resource.TestStep{{Config: config, ExpectError: d.ExpectError}}
		case TestExternalUpdateDataSource:
			tc.Steps = []resource.TestStep{initial, {Config: config, PreConfig: func() {
				if err := d.ExternalAction(); err != nil {
					t.Fatalf("ExternalAction: %v", err)
				}
			}, Check: v.VerifyExternalUpdate}}
		case TestChangedInputDataSource:
			tc.Steps = []resource.TestStep{initial, {Config: d.GetUpdatedTerraformConfig(), Check: v.VerifyChangedInput}}
		case TestIdempotencyDataSource:
			tc.Steps = []resource.TestStep{initial, {Config: config, Check: v.VerifyIdempotency}, {Config: config, PlanOnly: true, ExpectNonEmptyPlan: false}}
		default:
			t.Fatalf("no runner for %s", d.TestName)
		}
		t.Logf("[contractv1] %s: running resource.Test with %d steps", d.TestName, len(tc.Steps))
		resource.Test(t, tc)
	})
}
