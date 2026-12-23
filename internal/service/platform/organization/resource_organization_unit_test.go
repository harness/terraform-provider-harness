/*
Harness Organization — Terraform Resource Unit Tests (harness_platform_organization)

# Run all tests in this file

Run from the repository root without Harness credentials.

	go test ./internal/service/platform/organization/resource_organization_unit_test.go -v -count=1 -timeout=10m

# Unit tests

	default
	  Create directly when no import strategy is configured.
	missing, missingDiff
	  Create after confirmed absence under either import strategy.
	autoImportExternallyCreated
	  Read the existing organization and reconcile it with one update.
	equal
	  Adopt a matching object without writing to Harness.
	diff, equalDiff, applyDiff
	  Report changes or an exact match during planning. Check that a comparison
	  deferred to apply leaves the ID empty.
	forbidden, serverError, empty
	  Stop discovery on a permission error, server failure or empty response.
	wrongIdentity, wrongUpdateIdentity
	  Reject an unexpected identifier on read or update.
	emptyCreateResponse, emptyUpdateResponse, failedUpdate
	  Reject empty write responses and failed updates without adopting the
	  object.
	manualImport
	  Import example and refresh the ID and name from Harness.
	tags
	  Check the ordered tag differences in the diagnostic.
	tracked
	  Update a managed organization directly with diff_if_exists enabled.
	delete, failedDelete
	  Clear the ID after successful deletion and retain it on failure.
	invalidIdentity, invalidStrategy
	  Reject incomplete identity or an invalid strategy before any API call.
*/
package organization_test

import (
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/organization"
)

func TestUnitResourceOrganizationSafeImport(t *testing.T) {
	contractv1.SafeImportContract{
		Resource: organization.ResourceOrganization(),
		ImportID: "example",
		Entity:   "organization",
	}.RunResource(t)
}
