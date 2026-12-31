// SPDX-License-Identifier: BSD-3-Clause

package platform

import "strconv"

// checkReadiness refuses a join that waits for the boot of a host from a controller that powers none that boots, as the
// controller behind it would never answer.
func (p *Platform) checkReadiness() error {
	for i, j := range p.Topology.Joins {
		if j.Readiness == HostBootComplete && !p.Booting(j.From) {
			return refusal(topologyFile, ErrReference, "/joins/"+strconv.Itoa(i)+"/readiness: "+string(HostBootComplete)+
				", from a controller that powers no computer with a boot progress")
		}
	}
	return nil
}
