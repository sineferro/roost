// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"context"
	"testing"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/sanitize"
)

// limitTraceCost sets the decoded cost a trace is read under, and returns what puts it back.
func limitTraceCost(_ testing.TB, n int64) func() {
	sanitize.OnTraceCost(n)
	return func() { sanitize.OnTraceCost(0) }
}

// lowerVolatile reads volatile.json under n bytes in every capture directory a run opens, each of which the run must
// have given the default bound.
func lowerVolatile(t testing.TB, n int64) {
	t.Helper()
	t.Cleanup(func() { sanitize.OnBounds(nil) })
	sanitize.OnBounds(func(at, _ string, b *capdir.Bounds) {
		if b.Volatile != volatileCap {
			t.Errorf("the %s is read with volatile.json bounded to %d bytes, want %d", at, b.Volatile, volatileCap)
		}
		b.Volatile = n
	})
}

type drawsKey struct{}

// withDraws is ctx for a run, and what the run will have drawn.
func withDraws(ctx context.Context) (context.Context, *draws) {
	d := &draws{}
	return context.WithValue(ctx, drawsKey{}, d), d
}

func init() {
	sanitize.OnDrawn(func(ctx context.Context, all []sanitize.Drawn) {
		d, ok := ctx.Value(drawsKey{}).(*draws)
		if !ok {
			return
		}
		d.drew, d.all = true, nil
		for _, x := range all {
			d.all = append(d.all, drawnFor{string(x.Class), x.Value, x.Pseudonym, x.Shaped, x.Word, x.Image})
		}
	})
}
