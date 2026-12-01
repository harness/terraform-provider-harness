package v1

/*
	The Resource Provider builder framework uses the Terraform Plugin SDK v2 ResourceData ID to
	implement a resource provider.
*/

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ResourceState is opaque: the resource implementation owns its shape.
type ResourceState any

// ApiOpModel describes how the remote API behaves after a mutating call.
type ApiOpModel string

const (
	// AsyncApiOp means the API returns 2xx but observed state may lag;
	// the framework polls until PollDefinition.ResourceComparatorFn returns true.
	AsyncApiOp ApiOpModel = "async"
	// SyncApiOp means the API response already reflects final state;
	// no polling is performed after the mutation.
	SyncApiOp ApiOpModel = "sync"
)

// SourceOfDesiredState identifies where the desired state values are read from.
type SourceOfDesiredState string

const (
	// SourceTerraformConfig captures field values from the evaluated HCL config
	// (d.Get), not from prior state or remote.
	SourceTerraformConfig SourceOfDesiredState = "terraform_config"
)

// DesiredResourceState bundles the source label with the function that reads the desired state.
// Used by async ops to snapshot what the user wants before the API call, so the poller can
// compare it against observed state on each attempt.
type DesiredResourceState struct {
	// Source identifies where the desired state values are read from.
	Source SourceOfDesiredState
	// ToStateFromSourceFn reads the desired state from the identified source.
	ToStateFromSourceFn GetResourceStateFn
}

// ResourceProviderImplData is opaque shared data passed to every callback in the resource.
// The resource implementation owns its shape and interprets it as needed.
type ResourceProviderImplData any

// PollErrorKind classifies the error returned by a PollApiCallerFn.
type PollErrorKind int

const (
	// PollErrorNone indicates no error occurred.
	PollErrorNone PollErrorKind = iota

	// PollErrorRetryable indicates a transient failure.
	// Polling continues within the configured bounds.
	PollErrorRetryable

	// PollErrorTerminal indicates a failure that
	// requires polling to terminate immediately.
	PollErrorTerminal
)

// ApplyStateMappingsFn writes observed attributes via d.Set.
// It must not change the resource ID, including on failure.
type ApplyStateMappingsFn func(observed ResourceState, d *schema.ResourceData) error

type (
	// ApiCallerFn performs a mutating operation (create, update, or delete).
	// Must not change the resource ID.
	ApiCallerFn func(context.Context, *schema.ResourceData, interface{}, ResourceProviderImplData) error
	// ReadApiCallerFn fetches the current observed state from the remote API.
	// Must not change the resource ID.
	ReadApiCallerFn func(context.Context, *schema.ResourceData, interface{}, ResourceProviderImplData) (ResourceState, error)
	// PollApiCallerFn fetches observed state during convergence polling and classifies any error.
	// PollErrorRetryable continues polling; PollErrorTerminal aborts immediately.
	// Must not change the resource ID.
	PollApiCallerFn func(context.Context, *schema.ResourceData, interface{}, ResourceProviderImplData) (ResourceState, PollErrorKind, error)

	// GetResourceStateFn captures the desired state from Terraform config (d.Get only, no remote calls).
	// Must not change the resource ID.
	GetResourceStateFn func(*schema.ResourceData) (ResourceState, error)

	// ResourceStateComparatorFn compares desired and observed state; returns true when they have converged.
	ResourceStateComparatorFn func(desired, observed ResourceState) (bool, error)
	// ResourceIDFn derives a nonempty Terraform resource ID after a successful create API call.
	// It must not set the resource ID itself. An error means identity could not be established;
	// the remote resource may already exist.
	ResourceIDFn func(*schema.ResourceData) (string, error)
)

// PollDefinition controls convergence polling behaviour.
type PollDefinition struct {
	// InitialWait is how long to wait before the first poll attempt.
	InitialWait time.Duration
	// PollInterval is how long to wait between consecutive poll attempts.
	PollInterval time.Duration
	// MaxAttempts caps the number of poll attempts; 0 means unlimited (use MaxTimeout instead).
	MaxAttempts int
	// EachPollTimeout is the per-attempt context deadline; 0 means no per-attempt limit.
	EachPollTimeout time.Duration
	// MaxTimeout is the overall deadline for convergence; 0 means no overall limit.
	MaxTimeout time.Duration
	// PollFn retrieves observed state and classifies any error as retryable or terminal.
	PollFn PollApiCallerFn
	// ResourceComparatorFn compares desired state against the latest observed state;
	// returns true when the resource has converged.
	ResourceComparatorFn ResourceStateComparatorFn
	// CanReturnResourceState indicates whether PollFn returns the full authoritative
	// resource state on convergence. When true, the op handler applies
	// ReadAfterConverge.ApplyStateMappings directly to the last observed state —
	// no separate read call is made. When false, the handler calls
	// ReadAfterConverge.ReadApiCallerFn to fetch authoritative state after convergence.
	CanReturnResourceState bool
}

// ResourceOpDefinition holds fields common to all mutating operations (Create, Update, Delete).
type ResourceOpDefinition struct {
	// ApiOpModel controls whether the API is async (poll until converged) or sync (no polling).
	ApiOpModel ApiOpModel
	// ApiCallerFn is the caller that performs the mutation — wraps any external call
	// such as a remote API, filesystem write, or secret generation.
	ApiCallerFn ApiCallerFn
	// DesiredState captures where the desired state comes from and how to read it.
	// Required when ApiOpModel is AsyncApiOp.
	DesiredState DesiredResourceState
	// PollDefinition controls convergence polling after the mutating call.
	// Required when ApiOpModel is AsyncApiOp.
	PollDefinition *PollDefinition
	// ReadAfterConverge is called by the op handler after polling converges to fetch
	// authoritative state and apply it to Terraform schema. Required for create and
	// update AsyncApiOp; not used for delete.
	ReadAfterConverge ReadOpApiDefinition
	// ProviderImplData is opaque, caller-defined data passed unchanged to the operation callbacks.
	ProviderImplData ResourceProviderImplData
}

// CreateOpApiDefinition describes the Create operation.
type CreateOpApiDefinition struct {
	ResourceOpDefinition
	// GetResourceID derives the Terraform resource ID from schema state after a successful create.
	GetResourceID ResourceIDFn
}

// ReadOpApiDefinition describes the Read operation.
type ReadOpApiDefinition struct {
	ReadApiCallerFn ReadApiCallerFn
	// HandleNotFoundFn evaluates a successful remote observation.
	// Return true only when the managed resource is confirmed absent.
	// The framework then clears its ID. Unknown existence is not absence.
	HandleNotFoundFn func(ResourceState) bool
	// ApplyStateMappings writes the observed state into Terraform schema state.
	ApplyStateMappings ApplyStateMappingsFn
	// ProviderImplData is opaque, caller-defined data passed unchanged to the operation callbacks.
	ProviderImplData ResourceProviderImplData
}

// UpdateOpApiDefinition describes the Update operation.
type UpdateOpApiDefinition struct {
	ResourceOpDefinition
}

// DeleteOpApiDefinition describes the Delete operation.
type DeleteOpApiDefinition struct {
	ResourceOpDefinition
}

// ImporterFn parses an import ID from d.Id(), sets schema fields, and returns
// the populated ResourceData slice. It does not call a remote API.
type ImporterFn func(context.Context, *schema.ResourceData, interface{}) ([]*schema.ResourceData, error)

// ImportOpDefinition describes the Import operation.
type ImportOpDefinition struct {
	ImporterFn ImporterFn
}

func (op ImportOpDefinition) toResourceImporter() *schema.ResourceImporter {
	if op.ImporterFn == nil {
		return nil
	}
	return &schema.ResourceImporter{StateContext: schema.StateContextFunc(op.ImporterFn)}
}

// ResourceProviderDefinition groups schema and all five op definitions.
// Each op carries its own ProviderImplData; there is no shared definition-level data.
type ResourceProviderDefinition struct {
	Description string
	Schema      map[string]*schema.Schema
	Create      CreateOpApiDefinition
	Read        ReadOpApiDefinition
	Update      UpdateOpApiDefinition
	Delete      DeleteOpApiDefinition
	Import      ImportOpDefinition
}

// NewResourceProvider builds a *schema.Resource with all four CRUD context functions.
func NewResourceProvider(def ResourceProviderDefinition) (*schema.Resource, error) {
	if err := checkResourceProviderDefinition(def); err != nil {
		return nil, err
	}
	r := &schema.Resource{
		Description: def.Description,
		Schema:      def.Schema,
		Importer:    def.Import.toResourceImporter(),
	}
	setResourceProviderHandlers(r, def)
	return r, nil
}

func setResourceProviderHandlers(r *schema.Resource, def ResourceProviderDefinition) {
	if def.Create.ApiCallerFn != nil {
		r.CreateContext = setCreateOpHandler(def.Create)
	} else {
		r.CreateContext = notImplementedHandler("create")
	}
	if def.Read.ReadApiCallerFn != nil {
		r.ReadContext = setReadOpHandler(def.Read)
	} else {
		r.ReadContext = notImplementedHandler("read")
	}
	if def.Update.ApiCallerFn != nil {
		r.UpdateContext = setUpdateOpHandler(def.Update)
	} else {
		r.UpdateContext = notImplementedHandler("update")
	}
	if def.Delete.ApiCallerFn != nil {
		r.DeleteContext = setDeleteOpHandler(def.Delete)
	} else {
		r.DeleteContext = notImplementedHandler("delete")
	}
}

func notImplementedHandler(op string) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(_ context.Context, _ *schema.ResourceData, _ interface{}) diag.Diagnostics {
		return diag.Errorf("%s operation is not implemented for this resource", op)
	}
}

func setCreateOpHandler(op CreateOpApiDefinition) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return handleCreateOp(op, ctx, d, meta)
	}
}

func setReadOpHandler(op ReadOpApiDefinition) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return handleReadOp(op, ctx, d, meta)
	}
}

func setUpdateOpHandler(op UpdateOpApiDefinition) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return handleUpdateOp(op, ctx, d, meta)
	}
}

func setDeleteOpHandler(op DeleteOpApiDefinition) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return handleDeleteOp(op, ctx, d, meta)
	}
}

func handleCreateOp(op CreateOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var desired ResourceState
	if op.ApiOpModel == AsyncApiOp {
		var err error
		desired, err = op.DesiredState.ToStateFromSourceFn(d)
		if err != nil {
			return diag.FromErr(fmt.Errorf("capture desired state: %w", err))
		}
	}
	if err := op.ApiCallerFn(ctx, d, meta, op.ProviderImplData); err != nil {
		return diag.FromErr(fmt.Errorf("create remote resource: %w", err))
	}
	id, err := op.GetResourceID(d)
	if err != nil {
		return diag.FromErr(fmt.Errorf("create API succeeded; derive resource ID: %w", err))
	}
	if id == "" {
		return diag.Errorf("create API succeeded; derive resource ID: empty ID")
	}
	markResourceForStateUpsert(d, id)
	if op.ApiOpModel == AsyncApiOp {
		observed, err := pollUntilConverged(ctx, d, meta, desired, *op.PollDefinition, op.ProviderImplData)
		if err != nil {
			return diag.FromErr(fmt.Errorf("create API succeeded; converge resource: %w", err))
		}
		if diags := applyConvergedState(op.PollDefinition.CanReturnResourceState, observed, op.ReadAfterConverge, ctx, d, meta, "create"); diags != nil {
			return diags
		}
	}
	return nil
}

func handleReadOp(op ReadOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	observed, err := op.ReadApiCallerFn(ctx, d, meta, op.ProviderImplData)
	if err != nil {
		return diag.FromErr(fmt.Errorf("read remote resource: %w", err))
	}
	if op.HandleNotFoundFn != nil && op.HandleNotFoundFn(observed) {
		markResourceForStateRemoval(d)
		return nil
	}
	if op.ApplyStateMappings != nil {
		if err := op.ApplyStateMappings(observed, d); err != nil {
			return diag.FromErr(fmt.Errorf("read remote resource succeeded; map resource state: %w", err))
		}
	}
	return nil
}

func handleUpdateOp(op UpdateOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var desired ResourceState
	if op.ApiOpModel == AsyncApiOp {
		var err error
		desired, err = op.DesiredState.ToStateFromSourceFn(d)
		if err != nil {
			return diag.FromErr(fmt.Errorf("capture desired state: %w", err))
		}
	}
	if err := op.ApiCallerFn(ctx, d, meta, op.ProviderImplData); err != nil {
		return diag.FromErr(fmt.Errorf("update remote resource: %w", err))
	}
	if op.ApiOpModel == AsyncApiOp {
		observed, err := pollUntilConverged(ctx, d, meta, desired, *op.PollDefinition, op.ProviderImplData)
		if err != nil {
			return diag.FromErr(fmt.Errorf("update API succeeded; converge resource: %w", err))
		}
		if diags := applyConvergedState(op.PollDefinition.CanReturnResourceState, observed, op.ReadAfterConverge, ctx, d, meta, "update"); diags != nil {
			return diags
		}
	}
	return nil
}

func handleDeleteOp(op DeleteOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var desired ResourceState
	if op.ApiOpModel == AsyncApiOp {
		var err error
		desired, err = op.DesiredState.ToStateFromSourceFn(d)
		if err != nil {
			return diag.FromErr(fmt.Errorf("capture desired state: %w", err))
		}
	}
	if err := op.ApiCallerFn(ctx, d, meta, op.ProviderImplData); err != nil {
		return diag.FromErr(fmt.Errorf("delete remote resource: %w", err))
	}
	if op.ApiOpModel == AsyncApiOp {
		if _, err := pollUntilConverged(ctx, d, meta, desired, *op.PollDefinition, op.ProviderImplData); err != nil {
			return diag.FromErr(fmt.Errorf("delete API succeeded; converge resource: %w", err))
		}
		markResourceForStateRemoval(d)
	}
	return nil
}

func applyConvergedState(canReturnResourceState bool, observed ResourceState, readDef ReadOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}, opName string) diag.Diagnostics {
	if canReturnResourceState {
		if readDef.ApplyStateMappings != nil {
			if err := readDef.ApplyStateMappings(observed, d); err != nil {
				return diag.FromErr(fmt.Errorf("%s API succeeded; map resource state: %w", opName, err))
			}
		}
		return nil
	}
	observed, err := readDef.ReadApiCallerFn(ctx, d, meta, readDef.ProviderImplData)
	if err != nil {
		return diag.FromErr(fmt.Errorf("%s API succeeded; read after converge: %w", opName, err))
	}
	if readDef.HandleNotFoundFn != nil && readDef.HandleNotFoundFn(observed) {
		markResourceForStateRemoval(d)
		return nil
	}
	if readDef.ApplyStateMappings != nil {
		if err := readDef.ApplyStateMappings(observed, d); err != nil {
			return diag.FromErr(fmt.Errorf("%s API succeeded; map resource state: %w", opName, err))
		}
	}
	return nil
}

func checkResourceProviderDefinition(def ResourceProviderDefinition) error {
	if len(def.Schema) == 0 {
		return errors.New("schema is required")
	}
	if def.Create.ApiCallerFn != nil {
		if err := validateCreateOp(def.Create); err != nil {
			return fmt.Errorf("create: %w", err)
		}
	}
	if def.Update.ApiCallerFn != nil {
		if err := validateUpdateOp(def.Update); err != nil {
			return fmt.Errorf("update: %w", err)
		}
	}
	if def.Delete.ApiCallerFn != nil {
		if err := validateDeleteOp(def.Delete); err != nil {
			return fmt.Errorf("delete: %w", err)
		}
	}
	return nil
}

func validateCreateOp(op CreateOpApiDefinition) error {
	if op.GetResourceID == nil {
		return errors.New("GetResourceID is required")
	}
	if op.ApiOpModel != AsyncApiOp && op.ApiOpModel != SyncApiOp {
		return errors.New("ApiOpModel must be set")
	}
	if op.ApiOpModel == SyncApiOp {
		return errors.New("SyncApiOp is not implemented for create")
	}
	if op.ApiOpModel == AsyncApiOp {
		if op.DesiredState.ToStateFromSourceFn == nil {
			return errors.New("DesiredState.ToStateFromSourceFn is required for AsyncApiOp")
		}
		if err := isPollDefinitionMissing(op.PollDefinition); err != nil {
			return err
		}
		if !op.PollDefinition.CanReturnResourceState && op.ReadAfterConverge.ReadApiCallerFn == nil {
			return errors.New("ReadAfterConverge.ReadApiCallerFn is required when PollDefinition.CanReturnResourceState is false")
		}
	}
	return nil
}

func validateUpdateOp(op UpdateOpApiDefinition) error {
	if op.ApiOpModel != AsyncApiOp && op.ApiOpModel != SyncApiOp {
		return errors.New("ApiOpModel must be set")
	}
	if op.ApiOpModel == SyncApiOp {
		return errors.New("SyncApiOp is not implemented for update")
	}
	if op.ApiOpModel == AsyncApiOp {
		if op.DesiredState.ToStateFromSourceFn == nil {
			return errors.New("DesiredState.ToStateFromSourceFn is required for AsyncApiOp")
		}
		if err := isPollDefinitionMissing(op.PollDefinition); err != nil {
			return err
		}
		if !op.PollDefinition.CanReturnResourceState && op.ReadAfterConverge.ReadApiCallerFn == nil {
			return errors.New("ReadAfterConverge.ReadApiCallerFn is required when PollDefinition.CanReturnResourceState is false")
		}
	}
	return nil
}

func validateDeleteOp(op DeleteOpApiDefinition) error {
	if op.ApiOpModel != AsyncApiOp && op.ApiOpModel != SyncApiOp {
		return errors.New("ApiOpModel must be set")
	}
	if op.ApiOpModel == SyncApiOp {
		return errors.New("SyncApiOp is not implemented for delete")
	}
	if op.ApiOpModel == AsyncApiOp {
		if op.DesiredState.ToStateFromSourceFn == nil {
			return errors.New("DesiredState.ToStateFromSourceFn is required for AsyncApiOp")
		}
		if err := isPollDefinitionMissing(op.PollDefinition); err != nil {
			return err
		}
	}
	return nil
}

func isPollDefinitionMissing(p *PollDefinition) error {
	if p == nil {
		return errors.New("PollDefinition is required for AsyncApiOp")
	}
	if p.PollFn == nil || p.ResourceComparatorFn == nil {
		return errors.New("PollFn and ResourceComparatorFn are required")
	}
	return validatePollDefinition(p)
}

func validatePollDefinition(p *PollDefinition) error {
	if p.MaxAttempts < 0 || p.MaxTimeout < 0 || p.EachPollTimeout < 0 ||
		p.InitialWait < 0 || p.PollInterval < 0 {
		return errors.New("polling bounds and durations must be non-negative")
	}
	if p.MaxAttempts == 0 && p.MaxTimeout == 0 {
		return errors.New("specify positive MaxAttempts or MaxTimeout")
	}
	return nil
}

func pollUntilConverged(ctx context.Context, d *schema.ResourceData, meta interface{}, desired ResourceState, p PollDefinition, implData ResourceProviderImplData) (ResourceState, error) {
	if p.MaxTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.MaxTimeout)
		defer cancel()
	}
	if err := sleepOrCancel(ctx, p.InitialWait); err != nil {
		return nil, err
	}
	var lastRetryableErr error
	for attempt := 1; p.MaxAttempts == 0 || attempt <= p.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if lastRetryableErr != nil {
				return nil, fmt.Errorf("%w; last retryable error: %w", err, lastRetryableErr)
			}
			return nil, err
		}
		attemptCtx := ctx
		cancelAttempt := func() {}
		if p.EachPollTimeout > 0 {
			attemptCtx, cancelAttempt = context.WithTimeout(ctx, p.EachPollTimeout)
		}
		observed, pollErrKind, err := p.PollFn(attemptCtx, d, meta, implData)
		attemptErr := attemptCtx.Err()
		cancelAttempt()
		if ctxErr := ctx.Err(); ctxErr != nil {
			if lastRetryableErr != nil {
				return nil, fmt.Errorf("%w; last retryable error: %w", ctxErr, lastRetryableErr)
			}
			return nil, ctxErr
		}
		switch pollErrKind {
		case PollErrorRetryable:
			if err == nil {
				return nil, fmt.Errorf("poll attempt %d: retryable error kind without error", attempt)
			}
			if attemptErr != nil && !errors.Is(err, attemptErr) {
				lastRetryableErr = errors.Join(err, attemptErr)
			} else {
				lastRetryableErr = err
			}
		case PollErrorTerminal:
			if err == nil {
				return nil, fmt.Errorf("poll attempt %d: terminal error kind without error", attempt)
			}
			if attemptErr != nil && !errors.Is(err, attemptErr) {
				err = errors.Join(err, attemptErr)
			}
			return nil, fmt.Errorf("poll attempt %d (terminal): %w", attempt, err)
		case PollErrorNone:
			if err != nil {
				return nil, fmt.Errorf("poll attempt %d: unexpected error on success path: %w", attempt, err)
			}
			if attemptErr != nil {
				return nil, fmt.Errorf("poll attempt %d: %w", attempt, attemptErr)
			}
			done, compareErr := p.ResourceComparatorFn(desired, observed)
			if compareErr != nil {
				return nil, fmt.Errorf("compare attempt %d: %w", attempt, compareErr)
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if done {
				return observed, nil
			}
		default:
			return nil, fmt.Errorf("poll attempt %d: invalid PollErrorKind %d", attempt, pollErrKind)
		}
		if p.MaxAttempts > 0 && attempt == p.MaxAttempts {
			break
		}
		if err := sleepOrCancel(ctx, p.PollInterval); err != nil {
			if lastRetryableErr != nil {
				return nil, fmt.Errorf("%w; last retryable error: %w", err, lastRetryableErr)
			}
			return nil, err
		}
	}
	if lastRetryableErr != nil {
		return nil, fmt.Errorf("did not converge within %d attempts; last retryable error: %w", p.MaxAttempts, lastRetryableErr)
	}
	return nil, fmt.Errorf("did not converge within %d attempts", p.MaxAttempts)
}

func markResourceForStateUpsert(d *schema.ResourceData, id string) {
	d.SetId(id)
}

func markResourceForStateRemoval(d *schema.ResourceData) {
	d.SetId("")
}

func sleepOrCancel(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d < 0 {
		return fmt.Errorf("sleep duration cannot be negative: %s", d)
	}
	if d == 0 {
		return nil
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
