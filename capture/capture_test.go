// SPDX-License-Identifier: BSD-3-Clause

package capture_test

import (
	"context"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/testing/stubbmc"
)

// runOn is a run, with no clock of its own, against a BMC that plays script on clk.
func runOn(t *testing.T, now time.Time, script *stubbmc.Script, clk clock.Clock) (*capture.Run, *stubbmc.Server) {
	t.Helper()
	pipes := new(stubbmc.Pipes)
	b := stubbmc.New(script, clk)
	if err := b.StartOn(pipes); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	out, err := capture.MakeDir(filepath.Join(t.TempDir(), "out"), "plat", now)
	if err != nil {
		t.Fatal(err)
	}
	return &capture.Run{Target: &url.URL{Scheme: "https", Host: b.Addr()},
		Auth: capture.Auth{User: "admin", Password: "fake-pass"},
		Limits: capture.Limits{Timeout: time.Minute, Retries: 3, ErrorRun: 1001, MaxRequests: 1000, MaxRuntime: time.Hour,
			ReloginWindow: time.Minute, MaxBody: 1 << 20, LogPages: 2, LogEntries: 20, MaxMembers: 200, MaxLinks: 1000,
			MaxLinkBytes: 1 << 20, HealthFails: 3, MaxUnhealthy: time.Hour, ProbeTimeout: time.Minute},
		Out: out, Dial: pipes.Dial, Platform: "plat", Role: "bmc", Insecure: true,
		Resolver: &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("no name server in tests")
		}}}, b
}

// A run given no clock runs on the wall clock.
func TestRunOnNoClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := runOn(t, time.Now(), &stubbmc.Script{Auth: &stubbmc.Auth{User: "admin", Password: "fake-pass"},
			Sessions: &stubbmc.Sessions{Location: stubbmc.LocationPath, Delete: stubbmc.DeleteOK}}, clock.Real())
		start := time.Now().UTC()
		if sum, err := r.Do(t.Context()); err != nil || sum.Logout != nil {
			t.Fatalf("Do = %+v, %v", sum, err)
		}
		c, err := capdir.Open(r.Out.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if got := c.Capture.Start; !got.Equal(start) {
			t.Errorf("the capture starts at %v, want %v", got, start)
		}
	})
}

// A signal leaves the run waiting on a logout the BMC never answers; a second one abandons it, and the run ends with
// the logout failed. The run's own goroutines, the abandon watcher among them, run here under the race detector.
func TestAbandonEndsAHungLogout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		epoch := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
		clk := clock.NewDriven(epoch) // never advanced, so nothing but the abandon ends the logout
		r, b := runOn(t, epoch, &stubbmc.Script{Auth: &stubbmc.Auth{User: "admin", Password: "fake-pass"},
			Sessions: &stubbmc.Sessions{Location: stubbmc.LocationPath, Delete: stubbmc.DeleteHang}},
			stubbmc.HoldClock{Clock: clk})
		abandon := make(chan struct{})
		r.Clock, r.Abandon = clk, abandon
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		type result struct {
			sum capture.Summary
			err error
		}
		done := make(chan result, 1)
		go func() {
			sum, err := r.Do(ctx)
			done <- result{sum, err}
		}()
		deleted := func(log []stubbmc.Entry) bool {
			return slices.ContainsFunc(log, func(e stubbmc.Entry) bool { return e.Method == "DELETE" })
		}
		if err := b.WaitLog(deleted, time.Hour); err != nil {
			t.Fatalf("the run never logged out: %v", err)
		}
		cancel()
		synctest.Wait()
		select {
		case res := <-done:
			t.Fatalf("a signal ended the logout's wait: %+v, %v", res.sum, res.err)
		default:
		}
		close(abandon)
		synctest.Wait()
		select {
		case res := <-done:
			if res.err != nil || res.sum.Logout == nil {
				t.Errorf("the abandoned run ended with logout error %v, Do's error %v; want a logout error alone",
					res.sum.Logout, res.err)
			}
		default:
			t.Fatal("the abandon left the run waiting on its logout")
		}
	})
}
