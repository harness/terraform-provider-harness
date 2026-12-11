package v1

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type fakeState struct{ value int }

func alwaysConverged(_, _ ResourceState) (bool, error) { return true, nil }
func neverConverged(_, _ ResourceState) (bool, error)  { return false, nil }

func makePollFn(kind PollErrorKind, err error, state ResourceState) PollApiCallerFn {
	return func(_ context.Context, _ *schema.ResourceData, _ interface{}, _ ResourceProviderImplData) (ResourceState, PollErrorKind, error) {
		return state, kind, err
	}
}

func mustFixedDelay(initialWait, pollInterval, eachPollTimeout time.Duration) FixedDelayStrategy {
	s, err := NewFixedDelayStrategy(initialWait, pollInterval, eachPollTimeout)
	if err != nil {
		panic(err)
	}
	return s
}

func mustPollDef(p PollDefinitionParams) PollDefinition {
	def, err := NewPollDefinition(p)
	if err != nil {
		panic(err)
	}
	return def
}

// baseStrategy uses zero delays so tests run instantly.
var baseStrategy = mustFixedDelay(0, time.Millisecond, time.Second)

func basePoll(pollFn PollApiCallerFn, comparator ResourceStateComparatorFn) PollDefinition {
	return mustPollDef(PollDefinitionParams{
		Strategy:               baseStrategy,
		MaxAttempts:            5,
		PollFn:                 pollFn,
		ResourceComparatorFn:   comparator,
		CanReturnResourceState: false,
	})
}

func TestPollUntilConverged(t *testing.T) {
	t.Parallel()
	desired := fakeState{value: 1}

	tests := []struct {
		name        string
		poll        PollDefinition
		wantErr     bool
		errContains string
		wantState   ResourceState
	}{
		{
			name:      "converges on first attempt",
			poll:      basePoll(makePollFn(PollErrorNone, nil, fakeState{value: 1}), alwaysConverged),
			wantState: fakeState{value: 1},
		},
		{
			name: "converges after retryable errors",
			poll: func() PollDefinition {
				attempt := 0
				return mustPollDef(PollDefinitionParams{
					Strategy:    baseStrategy,
					MaxAttempts: 5,
					PollFn: func(_ context.Context, _ *schema.ResourceData, _ interface{}, _ ResourceProviderImplData) (ResourceState, PollErrorKind, error) {
						attempt++
						if attempt < 3 {
							return nil, PollErrorRetryable, errors.New("transient")
						}
						return fakeState{value: 1}, PollErrorNone, nil
					},
					ResourceComparatorFn:   alwaysConverged,
					CanReturnResourceState: false,
				})
			}(),
			wantState: fakeState{value: 1},
		},
		{
			name:        "terminal error aborts immediately",
			poll:        basePoll(makePollFn(PollErrorTerminal, errors.New("fatal"), nil), alwaysConverged),
			wantErr:     true,
			errContains: "terminal",
		},
		{
			name:        "MaxAttempts exhausted with only retryable errors",
			poll:        basePoll(makePollFn(PollErrorRetryable, errors.New("transient"), nil), alwaysConverged),
			wantErr:     true,
			errContains: "did not converge",
		},
		{
			name:        "MaxAttempts exhausted without convergence",
			poll:        basePoll(makePollFn(PollErrorNone, nil, fakeState{value: 99}), neverConverged),
			wantErr:     true,
			errContains: "did not converge",
		},
		{
			name: "MaxTimeout exhausted",
			poll: mustPollDef(PollDefinitionParams{
				Strategy:               mustFixedDelay(0, 5*time.Millisecond, time.Second),
				MaxAttempts:            0,
				MaxTimeout:             20 * time.Millisecond,
				PollFn:                 makePollFn(PollErrorNone, nil, fakeState{value: 99}),
				ResourceComparatorFn:   neverConverged,
				CanReturnResourceState: false,
			}),
			wantErr: true,
		},
		{
			name:        "comparator error surfaces immediately",
			poll:        basePoll(makePollFn(PollErrorNone, nil, fakeState{value: 1}), func(_, _ ResourceState) (bool, error) { return false, errors.New("compare failed") }),
			wantErr:     true,
			errContains: "compare failed",
		},
		{
			name: "not-found observed state triggers not-converged loop until MaxAttempts",
			poll: basePoll(
				makePollFn(PollErrorNone, nil, fakeState{value: 0}),
				func(desired, observed ResourceState) (bool, error) {
					return observed.(fakeState).value == desired.(fakeState).value, nil
				},
			),
			wantErr:     true,
			errContains: "did not converge",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := pollUntilConverged(context.Background(), nil, nil, desired, tc.poll, nil)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.errContains != "" && !containsStr(err.Error(), tc.errContains) {
					t.Fatalf("error %q does not contain %q", err.Error(), tc.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.wantState {
				t.Fatalf("state: got %v, want %v", got, tc.wantState)
			}
		})
	}
}

func TestNewFixedDelayStrategy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		initialWait     time.Duration
		pollInterval    time.Duration
		eachPollTimeout time.Duration
		wantErr         bool
	}{
		{
			name:            "valid",
			initialWait:     500 * time.Millisecond,
			pollInterval:    2 * time.Second,
			eachPollTimeout: 10 * time.Second,
			wantErr:         false,
		},
		{
			name:            "zero initialWait is valid",
			initialWait:     0,
			pollInterval:    time.Second,
			eachPollTimeout: time.Second,
			wantErr:         false,
		},
		{
			name:            "negative initialWait",
			initialWait:     -1,
			pollInterval:    time.Second,
			eachPollTimeout: time.Second,
			wantErr:         true,
		},
		{
			name:            "zero pollInterval",
			initialWait:     0,
			pollInterval:    0,
			eachPollTimeout: time.Second,
			wantErr:         true,
		},
		{
			name:            "negative pollInterval",
			initialWait:     0,
			pollInterval:    -1,
			eachPollTimeout: time.Second,
			wantErr:         true,
		},
		{
			name:            "zero eachPollTimeout",
			initialWait:     0,
			pollInterval:    time.Second,
			eachPollTimeout: 0,
			wantErr:         true,
		},
		{
			name:            "negative eachPollTimeout",
			initialWait:     0,
			pollInterval:    time.Second,
			eachPollTimeout: -1,
			wantErr:         true,
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewFixedDelayStrategy(tc.initialWait, tc.pollInterval, tc.eachPollTimeout)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestNewPollDefinition(t *testing.T) {
	t.Parallel()
	noop := makePollFn(PollErrorNone, nil, nil)
	strategy := mustFixedDelay(0, time.Millisecond, time.Second)

	tests := []struct {
		name    string
		params  PollDefinitionParams
		wantErr bool
	}{
		{
			name:    "valid with MaxAttempts",
			params:  PollDefinitionParams{Strategy: strategy, MaxAttempts: 1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: false,
		},
		{
			name:    "valid with MaxTimeout",
			params:  PollDefinitionParams{Strategy: strategy, MaxTimeout: time.Second, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: false,
		},
		{
			name:    "both MaxAttempts and MaxTimeout zero",
			params:  PollDefinitionParams{Strategy: strategy, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			name:    "negative MaxAttempts",
			params:  PollDefinitionParams{Strategy: strategy, MaxAttempts: -1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			name:    "nil strategy",
			params:  PollDefinitionParams{MaxAttempts: 1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			name:    "nil PollFn",
			params:  PollDefinitionParams{Strategy: strategy, MaxAttempts: 1, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			name:    "nil ResourceComparatorFn",
			params:  PollDefinitionParams{Strategy: strategy, MaxAttempts: 1, PollFn: noop},
			wantErr: true,
		},
		{
			name:    "invalid strategy propagates error",
			params:  PollDefinitionParams{Strategy: mustFixedDelayUnchecked(-1, time.Second, time.Second), MaxAttempts: 1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewPollDefinition(tc.params)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// mustFixedDelayUnchecked bypasses validation to allow constructing invalid strategies in tests.
func mustFixedDelayUnchecked(initialWait, pollInterval, eachPollTimeout time.Duration) FixedDelayStrategy {
	return FixedDelayStrategy{initialWait: initialWait, pollInterval: pollInterval, eachPollTimeout: eachPollTimeout}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
