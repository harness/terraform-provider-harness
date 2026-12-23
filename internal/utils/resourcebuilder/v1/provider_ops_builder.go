package v1

/*
	The Resource Provider builder framework uses the Terraform Plugin SDK v2 ResourceData ID to
	implement a resource provider.
*/

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/harness/terraform-provider-harness/internal"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
	// ResourceIDFn derives a nonempty Terraform ID from configuration or mapped state.
	// It must not set the resource ID itself. An error means identity could not be established;
	// the remote resource may already exist.
	ResourceIDFn func(*schema.ResourceData) (string, error)
)

// PollAttemptDefinition defines the timing parameters for an individual poll attempt.
// Use NewPollAttemptDefinition to construct — direct struct literals are not allowed.
type PollAttemptDefinition struct {
	delayBeforeAttempt time.Duration
	attemptTimeout     time.Duration
}

// NewPollAttemptDefinition constructs a PollAttemptDefinition.
// delayBeforeAttempt is how long to wait before making this attempt (must be >= 0).
// attemptTimeout is the per-attempt context deadline (must be > 0).
func NewPollAttemptDefinition(delayBeforeAttempt, attemptTimeout time.Duration) (PollAttemptDefinition, error) {
	if delayBeforeAttempt < 0 {
		return PollAttemptDefinition{}, fmt.Errorf("delayBeforeAttempt must be non-negative, got %s", delayBeforeAttempt)
	}
	if attemptTimeout <= 0 {
		return PollAttemptDefinition{}, fmt.Errorf("attemptTimeout must be positive, got %s", attemptTimeout)
	}
	return PollAttemptDefinition{delayBeforeAttempt: delayBeforeAttempt, attemptTimeout: attemptTimeout}, nil
}

// PollStrategy determines the timing parameters for each poll attempt.
type PollStrategy interface {
	validate() error
	// getPollAttemptDefinition returns the timing for the given attempt. Attempt numbering starts at 1.
	getPollAttemptDefinition(attempt int) PollAttemptDefinition
}

// FixedDelayStrategy uses a constant delay between consecutive poll attempts
// and a fixed per-attempt timeout. Use NewFixedDelayStrategy to construct.
type FixedDelayStrategy struct {
	initialWait     time.Duration
	pollInterval    time.Duration
	eachPollTimeout time.Duration
}

// NewFixedDelayStrategy constructs a FixedDelayStrategy.
// initialWait is the delay before the very first poll attempt (must be >= 0).
// pollInterval is the delay between consecutive poll attempts (must be > 0).
// eachPollTimeout is the per-attempt context deadline (must be > 0).
func NewFixedDelayStrategy(initialWait, pollInterval, eachPollTimeout time.Duration) (FixedDelayStrategy, error) {
	s := FixedDelayStrategy{initialWait: initialWait, pollInterval: pollInterval, eachPollTimeout: eachPollTimeout}
	if err := s.validate(); err != nil {
		return FixedDelayStrategy{}, err
	}
	return s, nil
}

func (s FixedDelayStrategy) validate() error {
	if s.initialWait < 0 {
		return fmt.Errorf("initialWait must be non-negative, got %s", s.initialWait)
	}
	if s.pollInterval <= 0 {
		return fmt.Errorf("pollInterval must be positive, got %s", s.pollInterval)
	}
	if s.eachPollTimeout <= 0 {
		return fmt.Errorf("eachPollTimeout must be positive, got %s", s.eachPollTimeout)
	}
	return nil
}

func (s FixedDelayStrategy) getPollAttemptDefinition(attempt int) PollAttemptDefinition {
	delay := s.pollInterval
	if attempt == 1 {
		delay = s.initialWait
	}
	return PollAttemptDefinition{delayBeforeAttempt: delay, attemptTimeout: s.eachPollTimeout}
}

// PollDefinition controls convergence polling behaviour.
// Use NewPollDefinition to construct — direct struct literals are not allowed.
type PollDefinition struct {
	strategy               PollStrategy
	maxAttempts            int
	maxTimeout             time.Duration
	pollFn                 PollApiCallerFn
	resourceComparatorFn   ResourceStateComparatorFn
	canReturnResourceState bool
}

// PollDefinitionParams holds all parameters for constructing a PollDefinition.
type PollDefinitionParams struct {
	// Strategy determines per-attempt timing (delay and timeout). Required.
	Strategy PollStrategy
	// MaxAttempts caps the number of poll attempts; 0 means unlimited (use MaxTimeout instead).
	// Must be >= 0. At least one of MaxAttempts or MaxTimeout must be positive.
	MaxAttempts int
	// MaxTimeout is the overall deadline for convergence. Must be > 0 if MaxAttempts is 0.
	MaxTimeout time.Duration
	// PollFn retrieves observed state and classifies any error as retryable or terminal. Required.
	PollFn PollApiCallerFn
	// ResourceComparatorFn compares desired state against the latest observed state. Required.
	ResourceComparatorFn ResourceStateComparatorFn
	// CanReturnResourceState indicates whether PollFn returns the full authoritative resource state
	// on convergence. When true, ReadAfterConverge.ApplyStateMappings is applied directly to the
	// last observed state — no separate read call is made. Must be explicitly set.
	CanReturnResourceState bool
}

// NewPollDefinition constructs and validates a PollDefinition from PollDefinitionParams.
func NewPollDefinition(p PollDefinitionParams) (PollDefinition, error) {
	if p.Strategy == nil {
		return PollDefinition{}, errors.New("strategy is required")
	}
	if err := p.Strategy.validate(); err != nil {
		return PollDefinition{}, fmt.Errorf("poll strategy: %w", err)
	}
	if p.PollFn == nil {
		return PollDefinition{}, errors.New("PollFn is required")
	}
	if p.ResourceComparatorFn == nil {
		return PollDefinition{}, errors.New("ResourceComparatorFn is required")
	}
	if p.MaxAttempts < 0 {
		return PollDefinition{}, fmt.Errorf("MaxAttempts must be non-negative, got %d", p.MaxAttempts)
	}
	if p.MaxTimeout < 0 {
		return PollDefinition{}, fmt.Errorf("MaxTimeout must be non-negative, got %s", p.MaxTimeout)
	}
	if p.MaxAttempts == 0 && p.MaxTimeout == 0 {
		return PollDefinition{}, errors.New("at least one of MaxAttempts or MaxTimeout must be positive")
	}
	return PollDefinition{
		strategy:               p.Strategy,
		maxAttempts:            p.MaxAttempts,
		maxTimeout:             p.MaxTimeout,
		pollFn:                 p.PollFn,
		resourceComparatorFn:   p.ResourceComparatorFn,
		canReturnResourceState: p.CanReturnResourceState,
	}, nil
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
	// GetResourceID is used after create and, for discovery, before create and after mapping remote state.
	GetResourceID ResourceIDFn
}

// ResourceNotFound signals confirmed absence during a managed read.
// Return &ResourceNotFound{Err: cause} only when the resource is known to be absent.
type ResourceNotFound struct {
	Err error
}

func (e *ResourceNotFound) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "resource not found"
}

func (e *ResourceNotFound) Unwrap() error { return e.Err }

// ReadOpApiDefinition describes the Read operation.
type ReadOpApiDefinition struct {
	ReadApiCallerFn ReadApiCallerFn
	// HandleNotFoundFn optionally classifies a successful observation.
	// Readers returning *ResourceNotFound can omit this callback.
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
		r.CreateContext = setCreateOpHandler(def)
		if def.supportsDiscovery() {
			r.CustomizeDiff = def.diffIfExists
		}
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

// Keep asynchronous resources on their existing create and poll lifecycle.
func (def ResourceProviderDefinition) supportsDiscovery() bool {
	return def.Create.ApiOpModel == SyncApiOp && def.Create.GetResourceID != nil &&
		def.Import.ImporterFn != nil && def.Read.ReadApiCallerFn != nil &&
		def.Read.ApplyStateMappings != nil
}

func (def ResourceProviderDefinition) validateResourceID(d *schema.ResourceData, expected string) error {
	actual, err := def.Create.GetResourceID(d)
	if err != nil {
		return err
	}
	if actual != expected || d.Id() != expected {
		return fmt.Errorf("unexpected remote ID for %s", expected)
	}
	return nil
}

func setCreateOpHandler(def ResourceProviderDefinition) schema.CreateContextFunc {
	discover := def.supportsDiscovery()
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		session, ok := meta.(*internal.Session)
		if ok && session != nil && session.ImportStrategy != "" &&
			discover && d.Id() == "" {
			return handleSafeImportOp(def, ctx, d, session)
		}

		return handleCreateOp(def.Create, ctx, d, meta)
	}
}

func handleSafeImportOp(def ResourceProviderDefinition, ctx context.Context,
	d *schema.ResourceData, session *internal.Session) diag.Diagnostics {

	if session.ImportStrategy != internal.ImportStrategyAutoImportIfExists &&
		session.ImportStrategy != internal.ImportStrategyDiffIfExists {
		return diag.Errorf("invalid import_strategy %q", session.ImportStrategy)
	}

	patchedConfigData, changed, err := def.getPatchedConfigForImport(ctx, d.Get, d.GetRawConfig(), session)
	if err != nil {
		return diag.FromErr(err)
	}

	if patchedConfigData == nil {
		return handleCreateOp(def.Create, ctx, d, session)
	}
	id := patchedConfigData.Id()

	if changed {
		if def.Update.ApiCallerFn == nil {
			return diag.Errorf("cannot reconcile %s: update is not supported", id)
		}
		if diags := handleUpdateOp(def.Update, ctx, patchedConfigData, session); diags.HasError() {
			return diags
		}
		if err := def.validateResourceID(patchedConfigData, id); err != nil {
			return diag.FromErr(err)
		}
	}

	// Publish the ID only after the read and any update have succeeded.
	for key := range def.Schema {
		if err := d.Set(key, patchedConfigData.Get(key)); err != nil {
			return diag.FromErr(err)
		}
	}
	markResourceForStateUpsert(d, id)
	return nil
}

func (def ResourceProviderDefinition) diffIfExists(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
	session, ok := meta.(*internal.Session)
	if !ok || session == nil || session.ImportStrategy != internal.ImportStrategyDiffIfExists || d.Id() != "" {
		return nil
	}
	// Unknown expressions are checked again when Create runs.
	raw := d.GetRawConfig()
	if !raw.IsNull() && !raw.IsWhollyKnown() {
		return nil
	}
	for key, f := range def.Schema {
		if !f.Computed && !d.NewValueKnown(key) {
			return nil
		}
	}
	_, _, err := def.getPatchedConfigForImport(ctx, d.Get, raw, session)
	return err
}

// getPatchedConfigForImport prepares state for adoption or reports the diff.
// A nil result without an error means the remote resource is confirmed absent.
func (def ResourceProviderDefinition) getPatchedConfigForImport(ctx context.Context,
	get func(string) interface{}, raw cty.Value, session *internal.Session) (*schema.ResourceData, bool, error) {
	// Omit CustomizeDiff to avoid recursively triggering discovery.
	resource := &schema.Resource{Schema: def.Schema}
	desiredConfigData, err := def.getDesiredConfigData(resource, get)
	if err != nil {
		return nil, false, err
	}

	remoteConfigData, err := def.getRemoteConfigData(ctx, resource, desiredConfigData, session)
	if err != nil || remoteConfigData == nil {
		return nil, false, err
	}

	desiredConfig := resourceConfig(resource, get, raw)
	return def.getPatchedConfigData(ctx, resource, remoteConfigData, desiredConfig, session)
}

func (def ResourceProviderDefinition) getDesiredConfigData(resource *schema.Resource, get func(string) interface{}) (*schema.ResourceData, error) {
	desiredConfigData := resource.Data(nil)
	for key, field := range def.Schema {
		if field.Computed && !field.Optional {
			continue
		}
		if err := desiredConfigData.Set(key, get(key)); err != nil {
			return nil, err
		}
	}
	id, err := def.Create.GetResourceID(desiredConfigData)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, fmt.Errorf("cannot discover resource without a complete identity")
	}
	desiredConfigData.SetId(id)
	return desiredConfigData, nil
}

func (def ResourceProviderDefinition) getRemoteConfigData(ctx context.Context, resource *schema.Resource, desiredConfigData *schema.ResourceData, session *internal.Session) (*schema.ResourceData, error) {
	id := desiredConfigData.Id()
	// Keep desired values out of observed state so unmapped fields cannot mask drift.
	remoteConfigData := resource.Data(nil)
	remoteConfigData.SetId(id)
	if diags := readIntoState(def.Read, ctx, desiredConfigData, remoteConfigData, session); diags.HasError() {
		return nil, fmt.Errorf("discover %s: %s", id, diags[0].Summary)
	}
	if remoteConfigData.Id() == "" {
		return nil, nil
	}
	if err := def.validateResourceID(remoteConfigData, id); err != nil {
		return nil, err
	}
	return remoteConfigData, nil
}

func (def ResourceProviderDefinition) getPatchedConfigData(ctx context.Context,
	resource *schema.Resource, remoteConfigData *schema.ResourceData,
	desiredConfig *terraform.ResourceConfig, session *internal.Session) (*schema.ResourceData, bool, error) {
	id := remoteConfigData.Id()
	// Let the SDK compute the patch against observed state. Update callbacks
	// then see the real old and new values through GetChange and HasChange.
	state := remoteConfigData.State()
	diff, err := resource.SimpleDiff(ctx, state, desiredConfig, session)
	if err != nil {
		return nil, false, err
	}
	patchedConfigData, err := schema.InternalMap(def.Schema).Data(state, diff)
	if err != nil {
		return nil, false, err
	}
	if session.ImportStrategy == internal.ImportStrategyDiffIfExists {
		return nil, false, fmt.Errorf("diff_if_exists: %s already exists in Harness (remote -> HCL)\n%s",
			id, def.describeChanges(patchedConfigData))
	}
	if diff.RequiresNew() {
		return nil, false, fmt.Errorf("cannot adopt %s: configuration requires replacement", id)
	}
	if diff.Empty() {
		return remoteConfigData, false, nil
	}
	return patchedConfigData, true, nil
}

func resourceConfig(r *schema.Resource, get func(string) interface{}, raw cty.Value) *terraform.ResourceConfig {
	if !raw.IsNull() && raw.IsWhollyKnown() && raw.Type().IsObjectType() {
		return terraform.NewResourceConfigShimmed(raw, r.CoreConfigSchema())
	}
	// Legacy SDK callers may supply only the resolved field values.
	values := map[string]interface{}{}
	for key, f := range r.Schema {
		if f.Computed && !f.Optional {
			continue
		}
		value := get(key)
		if set, ok := value.(*schema.Set); ok {
			value = set.List()
		}
		values[key] = value
	}
	return terraform.NewResourceConfigRaw(values)
}

func (def ResourceProviderDefinition) describeChanges(d *schema.ResourceData) string {
	var changes []string
	for _, key := range slices.Sorted(maps.Keys(def.Schema)) {
		field := def.Schema[key]
		if field.Computed && !field.Optional || !d.HasChange(key) {
			continue
		}
		before, after := d.GetChange(key)
		if field.Sensitive || field.WriteOnly {
			changes = append(changes, key+": (sensitive value changed)")
			continue
		}
		switch field.Type {
		case schema.TypeString:
			changes = append(changes, fmt.Sprintf("%s: %q -> %q", key, before, after))
		case schema.TypeSet:
			elem, ok := field.Elem.(*schema.Schema)
			if ok && elem.Type == schema.TypeString && !elem.Sensitive {
				changes = append(changes, fmt.Sprintf("%s: %q -> %q", key, sortedStrings(before), sortedStrings(after)))
			} else {
				changes = append(changes, key+": (changed)")
			}
		case schema.TypeList, schema.TypeMap:
			changes = append(changes, key+": (changed)")
		default:
			changes = append(changes, fmt.Sprintf("%s: %v -> %v", key, before, after))
		}
	}
	if len(changes) == 0 {
		return "no configuration differences"
	}
	return strings.Join(changes, "\n")
}

func sortedStrings(value interface{}) []string {
	var values []string
	for _, v := range value.(*schema.Set).List() {
		values = append(values, v.(string))
	}
	slices.Sort(values)
	return values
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
		if diags := applyConvergedState(op.PollDefinition.canReturnResourceState, observed, op.ReadAfterConverge, ctx, d, meta, "create"); diags != nil {
			return diags
		}
	}
	return nil
}

func handleReadOp(op ReadOpApiDefinition, ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	return readIntoState(op, ctx, d, d, meta)
}

// read returns found=false without an error only for confirmed absence.
func (op ReadOpApiDefinition) read(ctx context.Context, input *schema.ResourceData, meta interface{}) (ResourceState, bool, error) {
	observed, err := op.ReadApiCallerFn(ctx, input, meta, op.ProviderImplData)
	if err != nil {
		var missing *ResourceNotFound
		if errors.As(err, &missing) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if op.HandleNotFoundFn != nil && op.HandleNotFoundFn(observed) {
		return nil, false, nil
	}
	if observed == nil {
		return nil, false, errors.New("read returned empty state without confirming resource absence")
	}
	return observed, true, nil
}

func readIntoState(op ReadOpApiDefinition, ctx context.Context, input, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	observed, found, err := op.read(ctx, input, meta)
	if err != nil {
		return diag.FromErr(fmt.Errorf("read remote resource: %w", err))
	}
	if !found {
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
		if diags := applyConvergedState(op.PollDefinition.canReturnResourceState, observed, op.ReadAfterConverge, ctx, d, meta, "update"); diags != nil {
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
	}
	markResourceForStateRemoval(d)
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
	observed, found, err := readDef.read(ctx, d, meta)
	if err != nil {
		return diag.FromErr(fmt.Errorf("%s API succeeded; read after converge: %w", opName, err))
	}
	if !found {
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
	if op.ApiOpModel == AsyncApiOp {
		if op.DesiredState.ToStateFromSourceFn == nil {
			return errors.New("DesiredState.ToStateFromSourceFn is required for AsyncApiOp")
		}
		if err := isPollDefinitionMissing(op.PollDefinition); err != nil {
			return err
		}
		if !op.PollDefinition.canReturnResourceState && op.ReadAfterConverge.ReadApiCallerFn == nil {
			return errors.New("ReadAfterConverge.ReadApiCallerFn is required when PollDefinition.CanReturnResourceState is false")
		}
	}
	return nil
}

func validateUpdateOp(op UpdateOpApiDefinition) error {
	if op.ApiOpModel != AsyncApiOp && op.ApiOpModel != SyncApiOp {
		return errors.New("ApiOpModel must be set")
	}
	if op.ApiOpModel == AsyncApiOp {
		if op.DesiredState.ToStateFromSourceFn == nil {
			return errors.New("DesiredState.ToStateFromSourceFn is required for AsyncApiOp")
		}
		if err := isPollDefinitionMissing(op.PollDefinition); err != nil {
			return err
		}
		if !op.PollDefinition.canReturnResourceState && op.ReadAfterConverge.ReadApiCallerFn == nil {
			return errors.New("ReadAfterConverge.ReadApiCallerFn is required when PollDefinition.CanReturnResourceState is false")
		}
	}
	return nil
}

func validateDeleteOp(op DeleteOpApiDefinition) error {
	if op.ApiOpModel != AsyncApiOp && op.ApiOpModel != SyncApiOp {
		return errors.New("ApiOpModel must be set")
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
	// A PollDefinition constructed via NewPollDefinition is always valid;
	// a zero-value PollDefinition (struct literal bypass) is caught here.
	if p.pollFn == nil || p.resourceComparatorFn == nil {
		return errors.New("use NewPollDefinition to construct PollDefinition: PollFn and ResourceComparatorFn are required")
	}
	if p.strategy == nil {
		return errors.New("use NewPollDefinition to construct PollDefinition: strategy is required")
	}
	return nil
}

func pollUntilConverged(ctx context.Context, d *schema.ResourceData, meta interface{}, desired ResourceState, p PollDefinition, implData ResourceProviderImplData) (ResourceState, error) {
	if p.maxTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.maxTimeout)
		defer cancel()
	}
	var lastRetryableErr error
	for attempt := 1; p.maxAttempts == 0 || attempt <= p.maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if lastRetryableErr != nil {
				return nil, fmt.Errorf("%w; last retryable error: %w", err, lastRetryableErr)
			}
			return nil, err
		}
		attemptDef := p.strategy.getPollAttemptDefinition(attempt)
		if err := sleepOrCancel(ctx, attemptDef.delayBeforeAttempt); err != nil {
			if lastRetryableErr != nil {
				return nil, fmt.Errorf("%w; last retryable error: %w", err, lastRetryableErr)
			}
			return nil, err
		}
		attemptCtx := ctx
		cancelAttempt := func() {}
		if attemptDef.attemptTimeout > 0 {
			attemptCtx, cancelAttempt = context.WithTimeout(ctx, attemptDef.attemptTimeout)
		}
		observed, pollErrKind, err := p.pollFn(attemptCtx, d, meta, implData)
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
			done, compareErr := p.resourceComparatorFn(desired, observed)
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
		if p.maxAttempts > 0 && attempt == p.maxAttempts {
			break
		}
	}
	if lastRetryableErr != nil {
		return nil, fmt.Errorf("did not converge within %d attempts; last retryable error: %w", p.maxAttempts, lastRetryableErr)
	}
	return nil, fmt.Errorf("did not converge within %d attempts", p.maxAttempts)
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
