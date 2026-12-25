package periodic

import "context"

// PurgeInBatches repeats purge until it removes less than a full batch and returns the total removed. It stops with
// the total so far when ctx ends or a batch fails; batches already removed stay removed.
func PurgeInBatches(ctx context.Context, batch int, purge func(context.Context) (int64, error)) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		count, err := purge(ctx)
		if err != nil {
			return total, err
		}
		total += count
		if count < int64(batch) {
			return total, nil
		}
	}
}
