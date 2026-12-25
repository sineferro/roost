// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package machinefile

import (
	"sync"
	"sync/atomic"
	"testing"
)

// HoldParses makes each parse of a machine wait for the function it returns, until the test ends, and counts them in
// parses. waiting is the readings waiting on parses under way.
func HoldParses(t testing.TB) (parses *atomic.Int32, waiting func() int, release func()) {
	parses, hold := new(atomic.Int32), make(chan struct{})
	was := parse
	parse = func(data []byte) (reading, error) {
		parses.Add(1)
		<-hold
		return was(data)
	}
	t.Cleanup(func() { parse = was })
	return parses, func() int {
		flights.Lock()
		defer flights.Unlock()
		n := 0
		for _, f := range flights.at {
			n += f.waiting
		}
		return n
	}, sync.OnceFunc(func() { close(hold) })
}
