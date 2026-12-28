package pipeline

import (
	"context"
	"net/http"

	"github.com/antihax/optional"
	"github.com/harness/harness-openapi-go-client/nextgen"
)

// The pipeline APIs exist at three scopes. A pipeline is project-scoped when
// project_id is set, org-scoped when only org_id is set, and account-scoped
// when neither is set. Account and org pipelines accept V1 YAML only and need
// the PIPE_ACCOUNT_ORG_LEVEL_PIPELINES feature flag.

type pipelineGetOpts struct {
	BranchName   optional.String
	ConnectorRef optional.String
	RepoName     optional.String
}

func getPipeline(ctx context.Context, c *nextgen.APIClient, org, project, id string, o pipelineGetOpts) (nextgen.PipelineGetResponseBody, *http.Response, error) {
	account := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.PipelinesApi.GetPipeline(ctx, org, project, id, &nextgen.PipelinesApiGetPipelineOpts{
			HarnessAccount: account, BranchName: o.BranchName, ConnectorRef: o.ConnectorRef, RepoName: o.RepoName,
		})
	case org != "":
		return c.OrgPipelinesApi.GetPipelineOrg(ctx, org, id, &nextgen.OrgPipelinesApiGetPipelineOrgOpts{
			HarnessAccount: account, BranchName: o.BranchName, ConnectorRef: o.ConnectorRef, RepoName: o.RepoName,
		})
	default:
		return c.AccountPipelinesApi.GetPipelineAcc(ctx, id, &nextgen.AccountPipelinesApiGetPipelineAccOpts{
			HarnessAccount: account, BranchName: o.BranchName, ConnectorRef: o.ConnectorRef, RepoName: o.RepoName,
		})
	}
}

func createPipeline(ctx context.Context, c *nextgen.APIClient, body nextgen.PipelineCreateRequestBody, org, project string) (*http.Response, error) {
	account := optional.NewString(c.AccountId)
	var httpResp *http.Response
	var err error
	switch {
	case project != "":
		_, httpResp, err = c.PipelinesApi.CreatePipeline(ctx, body, org, project,
			&nextgen.PipelinesApiCreatePipelineOpts{HarnessAccount: account})
	case org != "":
		_, httpResp, err = c.OrgPipelinesApi.CreatePipelineOrg(ctx, body, org,
			&nextgen.OrgPipelinesApiCreatePipelineOrgOpts{HarnessAccount: account})
	default:
		_, httpResp, err = c.AccountPipelinesApi.CreatePipelineAcc(ctx, body,
			&nextgen.AccountPipelinesApiCreatePipelineAccOpts{HarnessAccount: account})
	}
	return httpResp, err
}

func updatePipeline(ctx context.Context, c *nextgen.APIClient, body nextgen.PipelineUpdateRequestBody, org, project, id string) (*http.Response, error) {
	account := optional.NewString(c.AccountId)
	var httpResp *http.Response
	var err error
	switch {
	case project != "":
		_, httpResp, err = c.PipelinesApi.UpdatePipeline(ctx, body, org, project, id,
			&nextgen.PipelinesApiUpdatePipelineOpts{HarnessAccount: account})
	case org != "":
		_, httpResp, err = c.OrgPipelinesApi.UpdatePipelineOrg(ctx, body, org, id,
			&nextgen.OrgPipelinesApiUpdatePipelineOrgOpts{HarnessAccount: account})
	default:
		_, httpResp, err = c.AccountPipelinesApi.UpdatePipelineAcc(ctx, body, id,
			&nextgen.AccountPipelinesApiUpdatePipelineAccOpts{HarnessAccount: account})
	}
	return httpResp, err
}

func deletePipeline(ctx context.Context, c *nextgen.APIClient, org, project, id string) (*http.Response, error) {
	account := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.PipelinesApi.DeletePipeline(ctx, org, project, id,
			&nextgen.PipelinesApiDeletePipelineOpts{HarnessAccount: account})
	case org != "":
		return c.OrgPipelinesApi.DeletePipelineOrg(ctx, org, id,
			&nextgen.OrgPipelinesApiDeletePipelineOrgOpts{HarnessAccount: account})
	default:
		return c.AccountPipelinesApi.DeletePipelineAcc(ctx, id,
			&nextgen.AccountPipelinesApiDeletePipelineAccOpts{HarnessAccount: account})
	}
}

func importPipelineFromGit(ctx context.Context, c *nextgen.APIClient, body *nextgen.PipelineImportRequestBody, org, project, id string) (*http.Response, error) {
	account := optional.NewString(c.AccountId)
	payload := optional.NewInterface(body)
	var httpResp *http.Response
	var err error
	switch {
	case project != "":
		_, httpResp, err = c.PipelinesApi.ImportPipelineFromGit(ctx, org, project, id,
			&nextgen.PipelinesApiImportPipelineFromGitOpts{Body: payload, HarnessAccount: account})
	case org != "":
		_, httpResp, err = c.OrgPipelinesApi.ImportPipelineFromGitOrg(ctx, org, id,
			&nextgen.OrgPipelinesApiImportPipelineFromGitOrgOpts{Body: payload, HarnessAccount: account})
	default:
		_, httpResp, err = c.AccountPipelinesApi.ImportPipelineFromGitAcc(ctx, id,
			&nextgen.AccountPipelinesApiImportPipelineFromGitAccOpts{Body: payload, HarnessAccount: account})
	}
	return httpResp, err
}

// updatePipelineGitMetadata calls the v1 git-metadata API. body is passed
// through unchanged so project scope keeps sending what it sent before.
func updatePipelineGitMetadata(ctx context.Context, c *nextgen.APIClient, body interface{}, org, project, id string) (*http.Response, error) {
	account := optional.NewString(c.AccountId)
	payload := optional.NewInterface(body)
	var httpResp *http.Response
	var err error
	switch {
	case project != "":
		_, httpResp, err = c.PipelinesApi.UpdatePipelineGitMetadata(ctx, org, project, id,
			&nextgen.PipelinesApiUpdatePipelineGitMetadataOpts{Body: payload, HarnessAccount: account})
	case org != "":
		_, httpResp, err = c.OrgPipelinesApi.UpdatePipelineGitMetadataOrg(ctx, org, id,
			&nextgen.OrgPipelinesApiUpdatePipelineGitMetadataOrgOpts{Body: payload, HarnessAccount: account})
	default:
		_, httpResp, err = c.AccountPipelinesApi.UpdatePipelineGitMetadataAcc(ctx, id,
			&nextgen.AccountPipelinesApiUpdatePipelineGitMetadataAccOpts{Body: payload, HarnessAccount: account})
	}
	return httpResp, err
}

func listPipelines(ctx context.Context, c *nextgen.APIClient, org, project string, page optional.Int32, limit optional.Int32) ([]nextgen.PipelineListResponseBody, *http.Response, error) {
	account := optional.NewString(c.AccountId)
	switch {
	case project != "":
		return c.PipelinesApi.ListPipelines(ctx, org, project,
			&nextgen.PipelinesApiListPipelinesOpts{HarnessAccount: account, Page: page, Limit: limit})
	case org != "":
		return c.OrgPipelinesApi.ListPipelinesOrg(ctx, org,
			&nextgen.OrgPipelinesApiListPipelinesOrgOpts{HarnessAccount: account, Page: page, Limit: limit})
	default:
		return c.AccountPipelinesApi.ListPipelinesAcc(ctx,
			&nextgen.AccountPipelinesApiListPipelinesAccOpts{HarnessAccount: account, Page: page, Limit: limit})
	}
}
