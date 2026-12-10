package fanout

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestMapKeepsOrderAndLimit(t *testing.T) {
	var running, peak atomic.Int32
	items := []int{5, 4, 3, 2, 1, 0}
	res := Map(context.Background(), items, 2, func(_ context.Context, n int) (int, error) {
		cur := running.Add(1)
		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}
		time.Sleep(time.Duration(n) * time.Millisecond)
		running.Add(-1)
		if n == 3 {
			return 0, errors.New("three")
		}
		return n * 10, nil
	})
	if peak.Load() > 2 {
		t.Fatalf("peak %d > limit 2", peak.Load())
	}
	for i, n := range items {
		if n == 3 {
			if res[i].Err == nil {
				t.Fatal("want error for 3")
			}
			continue
		}
		if res[i].Value != n*10 || res[i].Err != nil {
			t.Fatalf("item %d: %+v", n, res[i])
		}
	}
}

func TestMapCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := Map(ctx, []int{1, 2, 3}, 1, func(ctx context.Context, _ int) (int, error) {
		return 0, ctx.Err()
	})
	for _, r := range res {
		if !errors.Is(r.Err, context.Canceled) {
			t.Fatalf("want canceled, got %v", r.Err)
		}
	}
}
