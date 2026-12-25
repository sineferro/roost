// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package quantity

import (
	"cmp"
	"sync/atomic"
)

// OnRowBound sets the most stated rows one binding reads, so that a test reaches the bound with fewer measures than a
// bundle may hold. 0 undoes it.
func OnRowBound(n int) { bound.Store(int64(n)) }

var bound atomic.Int64

func rowBound() int { return cmp.Or(int(bound.Load()), maxRows) }

// The bounds a package test lowers: the places rows bind and the pointers tried, and the scalars kept of every body, by
// count and by bytes.
var (
	maxPlaces, maxTries     = placeBound, tryBound
	maxTotal, maxTotalBytes = totalBound, totalByteBound
)

// literalIndex tries a row of a literal path at that path alone, and one of a literal pointer at that pointer alone. A
// test turns it off to hold the index to the try at every place.
var literalIndex = true

// OnBodyRead has f called for each body that a binding reads. nil undoes it.
func OnBodyRead(f func()) { reading.Store(&f) }

var reading atomic.Pointer[func()]

// bodyRead is called for each body that a binding reads.
func bodyRead() {
	if f := reading.Load(); f != nil && *f != nil {
		(*f)()
	}
}

// OnStep has f called for each fact that finding identities looks at. nil undoes it.
func OnStep(f func()) { stepping.Store(&f) }

var stepping atomic.Pointer[func()]

// step is called for each fact that finding identities looks at, where one that many resources show could cost their square.
func step() {
	if f := stepping.Load(); f != nil && *f != nil {
		(*f)()
	}
}
