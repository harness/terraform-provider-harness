/*
Harness Organization — Terraform Data Source Unit Tests (harness_platform_organization)

# Run all tests in this file

Run from the repository root without Harness credentials.

	go test ./internal/service/platform/organization/data_source_organization_unit_test.go -v -count=1 -timeout=10m

# Unit tests

	dataByID
	  Read by identifier and verify the returned ID and name.
	dataMissing
	  Report a missing organization on HTTP 404 and leave the ID empty.
	dataInvalid
	  Reject a lookup without an identifier or name before making a request.
	dataByName
	  Read by name and verify the returned ID and name.
*/
package organization_test

import (
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/organization"
)

func TestUnitDataSourceOrganizationSafeImport(t *testing.T) {
	contractv1.SafeImportContract{
		DataSource: organization.DataSourceOrganization(),
		Entity:     "organization",
	}.RunDataSource(t)
}
