// Package fanout runs one function over many items in parallel.
package fanout

import (
	"context"
	"sync"
)

// Limit is the default number of items processed at once.
const Limit = 8

// Result is the outcome for the item at the same index.
type Result[O any] struct {
	Value O
	Err   error
}

// Map calls fn for every item with at most limit calls running at once and
// returns the results in item order. Items not started before ctx ends get ctx's error.
func Map[I, O any](ctx context.Context, items []I, limit int, fn func(context.Context, I) (O, error)) []Result[O] {
	results := make([]Result[O], len(items))
	sem := make(chan struct{}, max(limit, 1))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i].Err = ctx.Err()
				return
			}
			defer func() { <-sem }()
			v, err := fn(ctx, item)
			results[i] = Result[O]{Value: v, Err: err}
		})
	}
	wg.Wait()
	return results
}
