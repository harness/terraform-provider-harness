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

func basePoll(pollFn PollApiCallerFn, comparator ResourceStateComparatorFn) PollDefinition {
	return PollDefinition{
		PollInterval:         0,
		MaxAttempts:          5,
		PollFn:               pollFn,
		ResourceComparatorFn: comparator,
	}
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
				p := basePoll(nil, alwaysConverged)
				p.PollFn = func(_ context.Context, _ *schema.ResourceData, _ interface{}, _ ResourceProviderImplData) (ResourceState, PollErrorKind, error) {
					attempt++
					if attempt < 3 {
						return nil, PollErrorRetryable, errors.New("transient")
					}
					return fakeState{value: 1}, PollErrorNone, nil
				}
				return p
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
			poll: PollDefinition{
				PollInterval:         5 * time.Millisecond,
				MaxAttempts:          0,
				MaxTimeout:           20 * time.Millisecond,
				PollFn:               makePollFn(PollErrorNone, nil, fakeState{value: 99}),
				ResourceComparatorFn: neverConverged,
			},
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

func TestValidatePollDefinition(t *testing.T) {
	t.Parallel()
	noop := makePollFn(PollErrorNone, nil, nil)
	tests := []struct {
		name    string
		p       PollDefinition
		wantErr bool
	}{
		{
			name:    "valid with MaxAttempts",
			p:       PollDefinition{MaxAttempts: 1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: false,
		},
		{
			name:    "valid with MaxTimeout",
			p:       PollDefinition{MaxTimeout: time.Second, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: false,
		},
		{
			name:    "both zero",
			p:       PollDefinition{PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			name:    "negative MaxAttempts",
			p:       PollDefinition{MaxAttempts: -1, PollFn: noop, ResourceComparatorFn: alwaysConverged},
			wantErr: true,
		},
		{
			// nil PollFn/comparator is caught by validateAsyncOpDefinition, not validatePollDefinition
			name:    "missing PollFn passes validatePollDefinition",
			p:       PollDefinition{MaxAttempts: 1, ResourceComparatorFn: alwaysConverged},
			wantErr: false,
		},
		{
			name:    "missing comparator passes validatePollDefinition",
			p:       PollDefinition{MaxAttempts: 1, PollFn: noop},
			wantErr: false,
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validatePollDefinition(&tc.p)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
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
