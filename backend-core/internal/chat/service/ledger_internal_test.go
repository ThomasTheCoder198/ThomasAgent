package service

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

func ptrTo[T any](v T) *T { return &v }

func TestRun_NextCallKeyIsRunScopedAndSequential(t *testing.T) {
	id := uuid.New()
	r := &run{in: worker.ExecuteInput{Run: convmodel.Run{ID: id}}}

	require.Equal(t, fmt.Sprintf("run:%s:c1", id), r.nextCallKey())
	require.Equal(t, fmt.Sprintf("run:%s:c2", id), r.nextCallKey())
}

// R13: parallel tools and rewrites reserve their step numbers at once, so no two logical steps share one.
func TestRun_BeginStepReservesDistinctNumbersUnderConcurrency(t *testing.T) {
	r := &run{}
	const callers = 50
	steps := make([]int, callers)
	var wg sync.WaitGroup
	for i := range steps {
		wg.Go(func() { steps[i] = r.beginStep() })
	}
	wg.Wait()

	slices.Sort(steps)
	for i, step := range steps {
		require.Equal(t, i+1, step, "steps are 1..N with no gap and no repeat")
	}
	require.Equal(t, callers, r.currentStep())
}

// R3 and D6: which cost a call adds to the run total.
func TestBilledUsage(t *testing.T) {
	provider := genkitx.Usage{InputTokens: 10, OutputTokens: 2, CostUSD: ptrTo(0.02)}
	priced := usagemodel.Entry{CostUSD: ptrTo(0.015)}
	cases := map[string]struct {
		entry    usagemodel.Entry
		recorded bool
		err      error
		want     *float64
	}{
		"the ledger's priced cost replaces the provider's":  {entry: priced, recorded: true, want: ptrTo(0.015)},
		"an unknown cost stays unknown, never zero":         {entry: usagemodel.Entry{}, recorded: true, want: nil},
		"a call on an org's key adds no cost (D6)":          {recorded: false, want: nil},
		"a failed ledger write keeps the provider's figure": {err: errors.ErrInternalError, want: ptrTo(0.02)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := billedUsage(provider, tc.entry, tc.recorded, tc.err)

			require.Equal(t, tc.want, got.CostUSD)
			require.Equal(t, provider.InputTokens, got.InputTokens, "tokens always count")
			require.Equal(t, provider.OutputTokens, got.OutputTokens)
		})
	}
}
