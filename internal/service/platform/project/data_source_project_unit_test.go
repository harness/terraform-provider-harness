/*
Harness Project — Terraform Data Source Unit Tests (harness_platform_project)

# Run all tests in this file

Run from the repository root without Harness credentials.

	go test ./internal/service/platform/project/data_source_project_unit_test.go -v -count=1 -timeout=10m

# Unit tests

	dataByID
	  Read by identifier and verify ID, name, organization, color and modules.
	dataMissing
	  Report a missing project on HTTP 404 and leave the ID empty.
	dataInvalid
	  Reject a lookup without an identifier or name before making a request.
	dataByName
	  Read by name and verify ID, name, organization, color and modules.
*/
package project_test

import (
	"context"
	"testing"

	"github.com/harness/terraform-provider-harness/internal/acctest/contractv1"
	"github.com/harness/terraform-provider-harness/internal/service/platform/project"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
)

func TestUnitDataSourceProjectSafeImport(t *testing.T) {
	// Check project-specific fields on both successful contract lookups.
	source := project.DataSourceProject()
	read := source.ReadContext
	source.ReadContext = func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		diags := read(ctx, d, meta)
		if !diags.HasError() {
			assert.Equal(t, "scope", d.Get("org_id"))
			assert.Equal(t, "blue", d.Get("color"))
			assert.ElementsMatch(t, []interface{}{"CD"}, d.Get("modules").(*schema.Set).List())
		}
		return diags
	}
	contractv1.SafeImportContract{
		DataSource: source,
		Preserved:  map[string]interface{}{"modules": []interface{}{"CD"}, "color": "blue"},
		Entity:     "project",
		Scope:      map[string]string{"org_id": "orgIdentifier"},
	}.RunDataSource(t)
}
