// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package commands

import (
	"context"
	"net"
	"sync/atomic"

	"github.com/sineferro/libhootl/clock"
)

// OnCaptureClock makes the capture command read c in place of the real clock. nil undoes it.
func OnCaptureClock(c clock.Clock) { clocked.Store(&c) }

var clocked atomic.Pointer[clock.Clock]

func clockHook(real clock.Clock) clock.Clock {
	if c := clocked.Load(); c != nil && *c != nil {
		return *c
	}
	return real
}

// OnCaptureDial makes the capture command open its connections with f in place of a TCP dial, so a
// test can serve it over an in-memory network. nil undoes it.
func OnCaptureDial(f func(ctx context.Context, network, addr string) (net.Conn, error)) {
	dialing.Store(&f)
}

var dialing atomic.Pointer[func(ctx context.Context, network, addr string) (net.Conn, error)]

func dialHook(tcp func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context,
	network, addr string) (net.Conn, error) {
	if f := dialing.Load(); f != nil && *f != nil {
		return *f
	}
	return tcp
}

// OnCapturePhase calls f as a run that sanitizes begins its sanitize phase: the capture complete, its logout done and
// its directory still held. nil undoes it.
func OnCapturePhase(f func()) { phasing.Store(&f) }

var phasing atomic.Pointer[func()]

func phaseHook() {
	if f := phasing.Load(); f != nil && *f != nil {
		(*f)()
	}
}

// CaptureOrder ranks the conditions a run that sanitizes can end with.
var CaptureOrder = processOrder

// OnStoppable passes f the context of each run that a signal stops, as the run begins. What f returns is called once the
// context has ended and the next signal would end the process. nil undoes it.
func OnStoppable(f func(ctx context.Context) (freed func())) { stopping.Store(&f) }

var stopping atomic.Pointer[func(ctx context.Context) (freed func())]

func stoppableHook(ctx context.Context) (freed func()) {
	if f := stopping.Load(); f != nil && *f != nil {
		return (*f)(ctx)
	}
	return func() {}
}
