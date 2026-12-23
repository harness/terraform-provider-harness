// Package resourcebuilder preserves the original registry import path.
package resourcebuilder

import "github.com/harness/terraform-provider-harness/internal/utils/resourcebuilder/v1"

// Implementation exposes an implementation path for the deprecated flat registry.
type Implementation struct {
	Path string
}

// Deprecated: use v1.Registry for implementations using the v1 builders.
var Registry = legacyRegistry()

func legacyRegistry() []Implementation {
	var files []Implementation
	for _, entry := range v1.Registry {
		for _, provider := range []v1.ProviderFiles{entry.DataProvider, entry.ResourceProvider} {
			if provider.Implementation != "" {
				files = append(files, Implementation{Path: "terraform-provider-harness/" + provider.Implementation})
			}
		}
	}
	return files
}
