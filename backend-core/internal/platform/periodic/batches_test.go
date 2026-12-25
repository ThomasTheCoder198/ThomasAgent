package periodic

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

var errBatch = errors.New("batch failed")

func batches(counts []int64, failAt int, calls *int) func(context.Context) (int64, error) {
	return func(context.Context) (int64, error) {
		*calls++
		if *calls == failAt {
			return 1, errBatch
		}
		return counts[*calls-1], nil
	}
}

func TestPurgeInBatches_StopsAfterTheFirstShortBatch(t *testing.T) {
	calls := 0

	total, err := PurgeInBatches(t.Context(), 2, batches([]int64{2, 2, 1}, 0, &calls))

	require.NoError(t, err)
	require.Equal(t, int64(5), total)
	require.Equal(t, 3, calls)
}

func TestPurgeInBatches_KeepsTheTotalOfFinishedBatchesOnFailure(t *testing.T) {
	calls := 0

	total, err := PurgeInBatches(t.Context(), 2, batches([]int64{2, 2}, 2, &calls))

	require.ErrorIs(t, err, errBatch)
	require.Equal(t, int64(2), total, "the failed batch is not counted")
}

func TestPurgeInBatches_DoesNotStartOnAnEndedContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	calls := 0

	total, err := PurgeInBatches(ctx, 2, batches([]int64{2}, 0, &calls))

	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, total)
	require.Zero(t, calls)
}
