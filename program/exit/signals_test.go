// SPDX-License-Identifier: BSD-3-Clause

package exit_test

import (
	"os"
	"os/signal"
	"slices"
	"syscall"
	"testing"

	"github.com/sineferro/roost/program/exit"
)

func TestSignals(t *testing.T) {
	want := []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}
	if signal.Ignored(syscall.SIGHUP) {
		t.Skip("the tests run under nohup")
	}
	if got := exit.Signals(); !slices.Equal(got, want) {
		t.Errorf("Signals = %v, want %v", got, want)
	}
	signal.Ignore(syscall.SIGHUP)
	defer func() { // Reset alone leaves it ignored
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGHUP)
		signal.Stop(c)
	}()
	if got := exit.Signals(); !slices.Equal(got, want[:2]) {
		t.Errorf("under nohup Signals = %v, want %v", got, want[:2])
	}
}
