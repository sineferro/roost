// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/sineferro/roost/internal/record"
	"github.com/sineferro/roost/program/exit"
)

// failAccepts has the run's accepts fail with err, n times.
func failAccepts(t *testing.T, n int64, err error) {
	t.Helper()
	var calls atomic.Int64
	record.OnAccept(func() error {
		if calls.Add(1) <= n {
			return &net.OpError{Op: "accept", Net: "tcp", Err: err}
		}
		return nil
	})
	t.Cleanup(func() { record.OnAccept(nil) })
}

func TestAccept(t *testing.T) {
	t.Run("a run that is out of descriptors for a while goes on accepting", func(t *testing.T) {
		for _, errno := range []syscall.Errno{syscall.EMFILE, syscall.ENFILE} {
			failAccepts(t, 3, os.NewSyscallError("accept", errno))
			r := newRig(t, script(), nil)
			okExchange(t, r, get("/redfish/v1/", r.run.Addr()))
			r.finish()
		}
	})
	t.Run("a run that is stopped while it is out of descriptors ends as any other", func(t *testing.T) {
		short := make(chan struct{})
		var once sync.Once
		record.OnAccept(func() error {
			once.Do(func() { close(short) })
			return os.NewSyscallError("accept", syscall.EMFILE)
		})
		t.Cleanup(func() { record.OnAccept(nil) })
		r := newRig(t, script(), nil)
		<-short
		if _, e := r.stop(); e.code != 0 || e.err != nil {
			t.Errorf("the run ended %d (%v), want 0", e.code, e.err)
		}
	})
	t.Run("any other accept failure ends the run with exit 5", func(t *testing.T) {
		failAccepts(t, 1, errors.New("the listener broke"))
		r := newRig(t, script(), nil)
		e, ok := r.wait()
		if !ok {
			t.Fatal("the run went on after its listener failed")
		}
		var xe *exit.Error
		if e.code != 5 || !errors.As(e.err, &xe) || xe.Kind != exit.Internal {
			t.Errorf("the run ended %d (%v), want 5", e.code, e.err)
		}
	})
}

func TestTurnedAway(t *testing.T) {
	t.Run("a connection past the cap is closed and refused its handshake, however long the run takes to turn it away",
		func(t *testing.T) {
			defer limitConns(t, 2)()
			r := newRig(t, script(), nil)
			dialled := make(chan struct{})
			var taken atomic.Int64
			record.OnTakeOn(func() {
				if taken.Add(1) > 2 {
					<-dialled
				}
			})
			t.Cleanup(func() { record.OnTakeOn(nil) })
			for range 2 {
				frameOne(t, bufio.NewReader(r.sent(keptGet("/redfish/v1/", r.run.Addr()))), "GET")
			}
			c, err := tls.DialWithDialer(&net.Dialer{Timeout: failsafe}, "tcp", r.run.Addr(), r.clientTLS())
			close(dialled)
			var timeout net.Error
			switch {
			case err == nil:
				r.track(c)
				t.Error("a connection past the cap finished its handshake")
			case errors.As(err, &timeout) && timeout.Timeout():
				t.Errorf("a connection past the cap was left open: %v", err)
			}
			if tr, e := r.stop(); len(tr.Lines) != 2 || e.code != 10 {
				t.Errorf("%d lines, the run ended %d (%v); want the two served, and 10 for the one turned away",
					len(tr.Lines), e.code, e.err)
			}
		})
}
