package terrain

import (
	"context"
	"sync/atomic"
)

type progressKey struct{}

// Track makes work done with the context it returns tell report how far along
// it is, from 0 to 1. Only slow work does. report can be called from several
// goroutines at once, and out of order.
func Track(ctx context.Context, report func(share float64)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}

func tell(ctx context.Context, share float64) {
	if report, ok := ctx.Value(progressKey{}).(func(float64)); ok {
		report(min(1, share))
	}
}

// counted makes f tell how many of n calls are done. They are the part of the
// work from one share to another.
func counted(ctx context.Context, n int, from, to float64, f func(i int)) func(i int) {
	if ctx.Value(progressKey{}) == nil {
		return f
	}
	var done atomic.Int64
	return func(i int) {
		f(i)
		if d := done.Add(1); d%16 == 0 || int(d) == n {
			tell(ctx, from+(to-from)*float64(d)/float64(n))
		}
	}
}
