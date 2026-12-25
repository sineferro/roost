// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package machinefile_test

import (
	"fmt"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
)

var readsOnce atomic.Int32

// A machine of several MiB is parsed once by all that read it, one after another, each reading its caller's own.
func TestLargeMachineReadOnce(t *testing.T) {
	parses, _, release := machinefile.HoldParses(t)
	release()
	data := fmt.Appendf(large(6<<20), "# read one after another, run %d\n", readsOnce.Add(1))
	for range 3 {
		m, err := machinefile.Read(data)
		if err != nil || m.Resources[0].Path != "/redfish/v1/Things/0" {
			t.Fatalf("a machine of %d bytes = %v", len(data), err)
		}
		m.Resources[0].Path = "/redfish/v1/changed"
	}
	if n := parses.Load(); n != 1 {
		t.Errorf("a machine of %d bytes read three times is parsed %d times, want once", len(data), n)
	}
}

// A reading of a file another reading is parsing waits for that parse rather than parsing again, and is given a copy of
// its own.
func TestMachineReadOnce(t *testing.T) {
	// A file of its own each run, which no memo holds.
	data := fmt.Appendf(nil, "%s# read at once, run %d\n", root, readsOnce.Add(1))
	parses, waiting, release := machinefile.HoldParses(t)
	defer release()
	got := make(chan *machinefile.Machine, 3)
	for range 3 {
		go func() {
			m, err := machinefile.Read(data)
			if err != nil {
				t.Error(err)
			}
			got <- m
		}()
	}
	for parses.Load() < 1 || waiting() < 2 {
		runtime.Gosched()
	}
	release()
	a, b, c := <-got, <-got, <-got
	if n := parses.Load(); n != 1 {
		t.Fatalf("three readings at once parsed %d times, want once", n)
	}
	if a == nil || b == nil || c == nil || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(b, c) {
		t.Fatal("readings that waited got another machine than the parse's")
	}
	a.Resources[0].Path = "/redfish/v1/changed"
	if b.Resources[0].Path != "/redfish/v1" || c.Resources[0].Path != "/redfish/v1" {
		t.Error("readings of one parse share a machine")
	}
}
