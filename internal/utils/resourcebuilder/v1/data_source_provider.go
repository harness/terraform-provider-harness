package v1

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// DataSourceProviderDefinition describes a Terraform data source.
type DataSourceProviderDefinition struct {
	Description string
	Schema      map[string]*schema.Schema
	// ReadApiCallerFn retrieves observed state. ResourceData is read-only.
	ReadApiCallerFn ReadApiCallerFn
	// ApplyStateMappings maps attributes without modifying the ID.
	ApplyStateMappings ApplyStateMappingsFn
	// GetResourceID derives a nonempty ID without modifying ResourceData.
	GetResourceID ResourceIDFn
	// ProviderImplData is opaque caller-defined data passed unchanged.
	ProviderImplData ResourceProviderImplData
}

func NewDataSourceProvider(def DataSourceProviderDefinition) (*schema.Resource, error) {
	if err := checkDataSourceProviderDefinition(def); err != nil {
		return nil, err
	}
	r := &schema.Resource{Description: def.Description, Schema: def.Schema}
	setDataSourceProviderHandlers(r, def)
	return r, nil
}

func setDataSourceProviderHandlers(r *schema.Resource, def DataSourceProviderDefinition) {
	r.ReadContext = setDataSourceReadOpHandler(def)
}

func setDataSourceReadOpHandler(def DataSourceProviderDefinition) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return handleDataSourceReadOp(def, ctx, d, meta)
	}
}

func handleDataSourceReadOp(def DataSourceProviderDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	if err := ctx.Err(); err != nil {
		return diag.FromErr(err)
	}
	observed, err := def.ReadApiCallerFn(ctx, d, meta, def.ProviderImplData)
	if err != nil {
		return diag.FromErr(fmt.Errorf("read remote data source: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return diag.FromErr(err)
	}
	id, err := def.GetResourceID(d)
	if err != nil {
		return diag.FromErr(fmt.Errorf("derive data source ID: %w", err))
	}
	if def.ApplyStateMappings != nil {
		if err := def.ApplyStateMappings(observed, d); err != nil {
			return diag.FromErr(fmt.Errorf("map data source state: %w", err))
		}
	}
	// Name lookups can resolve the ID only after mapping the remote identifier.
	if id == "" && def.ApplyStateMappings != nil {
		id, err = def.GetResourceID(d)
		if err != nil {
			return diag.FromErr(fmt.Errorf("derive data source ID: %w", err))
		}
	}
	if id == "" {
		return diag.Errorf("derive data source ID: empty ID")
	}
	if err := ctx.Err(); err != nil {
		return diag.FromErr(err)
	}
	markResourceForStateUpsert(d, id)
	return nil
}

func checkDataSourceProviderDefinition(def DataSourceProviderDefinition) error {
	if len(def.Schema) == 0 {
		return errors.New("schema is required")
	}
	if def.ReadApiCallerFn == nil {
		return errors.New("ReadApiCallerFn is required")
	}
	if def.GetResourceID == nil {
		return errors.New("GetResourceID is required")
	}
	return nil
}
