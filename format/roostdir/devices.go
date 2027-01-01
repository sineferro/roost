// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/yamlfile"
)

// devices is the layout's directory of what has physics and is no emulated machine.
const devices = "devices"

// The most devices of a roost.
var maxDevices = 256

// Device is the device named name.
func (r *Roost) Device(name string) (*physics.Device, error) {
	if !naming.Valid(name) {
		return nil, refused(devices, yamlfile.ErrMissing)
	}
	if _, err := kind(r.root, devices, devices); err != nil {
		return nil, err
	}
	return one(r, devices, name, physics.MaxDeviceBytes, func(data []byte) (*physics.Device, error) {
		return physics.ReadDevice(data, nil)
	})
}

// checkDevices reads every device, and returns of each whether it has a circuit of coolant, and what they have that is probably
// a mistake.
func (r *Roost) checkDevices() (wet map[string]bool, notices []string, err error) {
	wet = map[string]bool{}
	err = each(r, devices, maxDevices, physics.MaxDeviceBytes, maxDevices*physics.MaxDeviceBytes, nodeReader(maxRoostNodes),
		physics.ReadDevice, func(name string, d *physics.Device) error {
			wet[name] = len(d.Coolant) > 0
			for _, says := range d.Notices {
				// A notice of the whole block begins with its colon.
				if !strings.HasPrefix(says, ":") {
					says = ": " + says
				}
				notices = append(notices, devices+"/"+name+".yaml"+says)
			}
			return nil
		})
	return wet, notices, err
}
