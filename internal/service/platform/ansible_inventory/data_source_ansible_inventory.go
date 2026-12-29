package ansible_inventory

import (
	"github.com/harness/terraform-provider-harness/helpers"
	"github.com/harness/terraform-provider-harness/internal/service/platform/config_variable_set"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DataSourceAnsibleInventory() *schema.Resource {
	resource := &schema.Resource{
		Description: "Data source for retrieving a Harness IaCM Ansible Inventory.",

		ReadContext: dataSourceAnsibleInventoryRead,

		Schema: inventorySchema(true),
	}
	resource.Schema[config_variable_set.AttachmentsKey] = config_variable_set.AttachmentsSchema(true, "inventory")
	helpers.SetProjectLevelDataSourceSchemaIdentifierRequired(resource.Schema)
	return resource
}
