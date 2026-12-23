/*
Harness Project — Terraform Resource Unit Tests (harness_platform_project)

# Run all tests in this file

Run from the repository root without Harness credentials.

	go test ./internal/service/platform/project/resource_project_unit_test.go -v -count=1 -timeout=10m

# Unit tests

	default
	  Create directly when no import strategy is configured.
	missing, missingDiff
	  Create after confirmed absence under either import strategy.
	autoImportExternallyCreated
	  Read the existing project and reconcile it with one update.
	equal
	  Adopt a matching object without writing to Harness.
	diff, equalDiff, applyDiff
	  Report changes or an exact match during planning. Check that a comparison
	  deferred to apply leaves the ID empty.
	forbidden, serverError, empty
	  Stop discovery on a permission error, server failure or empty response.
	wrongIdentity, wrongUpdateIdentity
	  Reject a different parent organization on read or a different project ID on update.
	configuredComputed
	  Apply an explicit color override to the existing project.
	emptyCreateResponse, emptyUpdateResponse, failedUpdate
	  Reject empty write responses and failed updates without adopting the
	  object.
	TestUnitResourceProjectInvalidImportID
	  Reject missing, incomplete and overqualified org_id/identifier paths.
	manualImport
	  Import scope/example and refresh the ID and name from Harness.
	tags
	  Check the ordered tag differences in the diagnostic.
	tracked
	  Update a managed project directly with diff_if_exists enabled.
	delete, failedDelete
	  Clear the ID after successful deletion and retain it on failure.
	invalidIdentity, invalidStrategy
	  Reject incomplete identity or an invalid strategy before any API call.
*/
package project_test

import (
	"context"
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/project"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

func TestUnitResourceProjectSafeImport(t *testing.T) {
	contractv1.SafeImportContract{
		Resource:  project.ResourceProject(),
		ImportID:  "scope/example",
		Preserved: map[string]interface{}{"modules": []interface{}{"CD"}, "color": "blue"},
		Entity:    "project",
		Scope:     map[string]string{"org_id": "orgIdentifier"},
	}.RunResource(t)
}

func TestUnitResourceProjectInvalidImportID(t *testing.T) {
	r := project.ResourceProject()
	for _, tc := range []struct{ name, id string }{
		{"missingScope", "payments"},
		{"emptyOrganization", "/payments"},
		{"emptyProject", "engineering/"},
		{"extraSegment", "engineering/payments/extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, r.Schema, nil)
			d.SetId(tc.id)
			states, err := r.Importer.StateContext(context.Background(), d, nil)
			require.ErrorContains(t, err, "org_id/identifier")
			require.Empty(t, states)
		})
	}
}
