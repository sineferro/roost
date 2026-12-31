// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// A host that leaves complete out has the default state there, so that no other of its states may have that name.
func TestDefaultComplete(t *testing.T) {
	const done = "SystemHardwareInitializationComplete"
	for host, says := range map[string]string{
		"{post: [{state: " + done + ", for: 1s}]}":                              "/hosts/host/post/0/state: a state named twice",
		"{noBoot: " + done + "}":                                                "/hosts/host/noBoot: a no-boot state",
		"{complete: OSRunning, post: [{state: " + done + ", for: 1s}]}":         "",
		"{complete: OSRunning, noBoot: " + done + "}":                           "",
		"{post: [{state: MemoryInitializationStarted, for: 1s}], noBoot: None}": "/noBoot: the state of a boot",
	} {
		hw := base["hardware.yaml"]
		i := strings.Index(hw, "hosts:")
		if i >= 0 {
			t.Fatal("the base has hosts")
		}
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw + "hosts: {host: " + host + "}\n"}), b1)
		if (err == nil) != (says == "") || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
			!strings.Contains(err.Error(), says)) {
			t.Errorf("%s: %v, want %q", host, err, says)
		}
	}
}
