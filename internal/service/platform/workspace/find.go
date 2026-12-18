package workspace

import (
	"context"
	"fmt"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/harness-go-sdk/harness/nextgen"
)

const (
	defaultLimit = int32(100)
	maxPages     = int32(1000)
)

type workspaceFilters struct {
	searchTerm string
	tags       []string
	statuses   []string
}

// List all workspaces across pages using the same filters on every request.
func findWorkspaces(ctx context.Context, orgID, projectID, accountID string, workspace *nextgen.WorkspacesApiService, filters workspaceFilters) ([]nextgen.IacmWorkspaceResourceSummary, *http.Response, error) {
	opts := &nextgen.WorkspacesApiWorkspacesListWorkspacesOpts{Limit: optional.NewInt32(defaultLimit)}
	if filters.searchTerm != "" {
		opts.SearchTerm = optional.NewString(filters.searchTerm)
	}
	if len(filters.tags) > 0 {
		opts.Tags = optional.NewInterface(filters.tags)
	}
	if len(filters.statuses) > 0 {
		opts.Status = optional.NewInterface(filters.statuses)
	}

	var all []nextgen.IacmWorkspaceResourceSummary
	for page := int32(1); ; page++ {
		opts.Page = optional.NewInt32(page)
		workspaces, resp, err := workspace.WorkspacesListWorkspaces(ctx, orgID, projectID, accountID, opts)
		if err != nil {
			return nil, resp, fmt.Errorf("list workspaces page %d: %w", page, err)
		}
		all = append(all, workspaces...)

		if len(workspaces) < int(defaultLimit) {
			return all, resp, nil
		}

		if page >= maxPages {
			return nil, resp, fmt.Errorf("list workspaces exceeded max pages (%d)", maxPages)
		}
	}
}
