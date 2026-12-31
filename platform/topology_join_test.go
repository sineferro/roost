// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// answering is the base tree's topology with a relay that waits for no host, for a tree whose BMC powers none that boots.
var answering = with("topology.yaml", "readiness: host-boot-complete", "readiness: always")

// A join that waits for the host's boot is from a controller that powers a computer with a boot progress.
func TestJoinReadiness(t *testing.T) {
	const at = "/joins/0/readiness: host-boot-complete, from a controller that powers no computer with a boot progress"
	noProgress := edit("hardware.yaml", "    regions: [power, boot-progress]\n", "    regions: [power]\n")
	noPower := edit("hardware.yaml", `sensors: ["psu*.*"], power: host,`, `sensors: ["psu*.*"],`)
	for _, c := range []struct {
		name  string
		edits map[string]string
	}{{"of a computer with no boot progress", noProgress}, {"of no computer", noPower}} {
		t.Run("a controller "+c.name, func(t *testing.T) {
			_, err := platform.Load(tree(c.edits), b1)
			if !errors.Is(err, platform.ErrReference) || !strings.HasPrefix(err.Error(), "platform: topology.yaml") ||
				!strings.HasSuffix(err.Error(), at) {
				t.Errorf("Load = %v, want it refused at %q", err, at)
			}
			c.edits["topology.yaml"] = answering
			if _, err := platform.Load(tree(c.edits), b1); err != nil {
				t.Errorf("Load = %v of a relay that always answers, want it taken", err)
			}
		})
	}
}
