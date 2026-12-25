// SPDX-License-Identifier: BSD-3-Clause

package machines_test

import (
	"runtime"
	"testing"

	"github.com/sineferro/roost/testing/machines"
)

const (
	system, chassis, manager = "/redfish/v1/Systems/1", "/redfish/v1/Chassis/1", "/redfish/v1/Managers/1"
	ports                    = "/redfish/v1/Systems/Board_0/Processors/Accel_1/Ports/"
	inventory                = "/redfish/v1/UpdateService/FirmwareInventory/"
)

// ours is tyto's machine named.
func ours(t *testing.T, name string) *machines.M { return machines.Named(t, name) }

// fatal records that the test it stands for was failed, and ends the goroutine running it as FailNow does.
type fatal struct {
	testing.TB
	failed bool
}

func (f *fatal) Helper() {}

func (f *fatal) Fatalf(string, ...any) {
	f.failed = true
	runtime.Goexit()
}

// fails says whether run fails the test it is given.
func fails(run func(tb testing.TB)) bool { return failsOn(&fatal{}, run) }

func failsOn(f *fatal, run func(tb testing.TB)) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(f)
	}()
	<-done
	return f.failed
}
