package input_set

import (
	"context"
	"fmt"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/harness-openapi-go-client/nextgen"
)

// Input sets live under a pipeline. The scope comes from org_id/project_id:
// both set = project, only org_id = org, neither = account.

type inputSetGetOpts struct {
	BranchName               optional.String
	ParentEntityConnectorRef optional.String
	ParentEntityRepoName     optional.String
}

func getInputSet(ctx context.Context, c *nextgen.APIClient, org, project, pipeline, id string, o inputSetGetOpts) (nextgen.InputSetResponseBody, *http.Response, error) {
	acc := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.InputSetsApi.GetInputSet(ctx, org, project, id, pipeline, &nextgen.InputSetsApiGetInputSetOpts{
			HarnessAccount: acc, BranchName: o.BranchName,
			ParentEntityConnectorRef: o.ParentEntityConnectorRef, ParentEntityRepoName: o.ParentEntityRepoName,
		})
	case org != "":
		return c.OrgInputSetsApi.GetInputSetOrg(ctx, org, id, pipeline, &nextgen.OrgInputSetsApiGetInputSetOrgOpts{
			HarnessAccount: acc, BranchName: o.BranchName,
			ParentEntityConnectorRef: o.ParentEntityConnectorRef, ParentEntityRepoName: o.ParentEntityRepoName,
		})
	default:
		return c.AccountInputSetsApi.GetInputSetAccount(ctx, id, pipeline, &nextgen.AccountInputSetsApiGetInputSetAccountOpts{
			HarnessAccount: acc, BranchName: o.BranchName,
			ParentEntityConnectorRef: o.ParentEntityConnectorRef, ParentEntityRepoName: o.ParentEntityRepoName,
		})
	}
}

func createInputSet(ctx context.Context, c *nextgen.APIClient, body nextgen.InputSetCreateRequestBody, org, project, pipeline string) (nextgen.InputSetResponseBody, *http.Response, error) {
	acc := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.InputSetsApi.CreateInputSet(ctx, body, pipeline, org, project, &nextgen.InputSetsApiCreateInputSetOpts{HarnessAccount: acc})
	case org != "":
		return c.OrgInputSetsApi.CreateInputSetOrg(ctx, body, pipeline, org, &nextgen.OrgInputSetsApiCreateInputSetOrgOpts{HarnessAccount: acc})
	default:
		return c.AccountInputSetsApi.CreateInputSetAccount(ctx, body, pipeline, &nextgen.AccountInputSetsApiCreateInputSetAccountOpts{HarnessAccount: acc})
	}
}

func updateInputSet(ctx context.Context, c *nextgen.APIClient, body nextgen.InputSetUpdateRequestBody, org, project, pipeline, id string) (nextgen.InputSetResponseBody, *http.Response, error) {
	acc := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.InputSetsApi.UpdateInputSet(ctx, body, pipeline, org, project, id, &nextgen.InputSetsApiUpdateInputSetOpts{HarnessAccount: acc})
	case org != "":
		return c.OrgInputSetsApi.UpdateInputSetOrg(ctx, body, pipeline, org, id, &nextgen.OrgInputSetsApiUpdateInputSetOrgOpts{HarnessAccount: acc})
	default:
		return c.AccountInputSetsApi.UpdateInputSetAccount(ctx, body, pipeline, id, &nextgen.AccountInputSetsApiUpdateInputSetAccountOpts{HarnessAccount: acc})
	}
}

func deleteInputSet(ctx context.Context, c *nextgen.APIClient, org, project, pipeline, id string) (*http.Response, error) {
	acc := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.InputSetsApi.DeleteInputSet(ctx, org, project, id, pipeline, &nextgen.InputSetsApiDeleteInputSetOpts{HarnessAccount: acc})
	case org != "":
		return c.OrgInputSetsApi.DeleteInputSetOrg(ctx, org, id, pipeline, &nextgen.OrgInputSetsApiDeleteInputSetOrgOpts{HarnessAccount: acc})
	default:
		return c.AccountInputSetsApi.DeleteInputSetAccount(ctx, id, pipeline, &nextgen.AccountInputSetsApiDeleteInputSetAccountOpts{HarnessAccount: acc})
	}
}

// errGitOpNotSupported is returned for git import and git metadata changes on
// account and org input sets. The API has no account or org endpoint for them.
func errGitOpNotSupported(op string) error {
	return fmt.Errorf("%s is only supported for project-level input sets; set org_id and project_id", op)
}
