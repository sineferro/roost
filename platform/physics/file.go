// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// MaxDeviceBytes is the most bytes the file of a device may hold.
const MaxDeviceBytes = 64 << 10

// The other bounds of the file, those of one document as yamlfile has them.
const maxDeviceNodes, maxDeviceWidth, maxDeviceDepth = 8 << 10, 1 << 10, 8

// deviceForm is a file of the kind Device: the keys of a block, of which it has no signal.
type deviceForm struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Block      `yaml:",inline"`
}

// ReadDevice reads the file of a thing that has physics and is no emulated machine, whose nodes are charged to shared where
// that is given. It names no signal, so the Device is Silent, and its feeds are its cords.
func ReadDevice(data []byte, shared *yamlfile.Reader) (*Device, error) {
	var f deviceForm
	y := yamlfile.New(yamlfile.Limits{Bytes: MaxDeviceBytes, Nodes: maxDeviceNodes, Width: maxDeviceWidth, Depth: maxDeviceDepth,
		KeyWork: 2 * maxDeviceWidth * maxDeviceWidth})
	err := y.Document(data, "Device", &f, func(doc *yaml.Node) error { return yamlfile.NoNull(yamlfile.Below(doc), "") })
	if err == nil && shared != nil {
		err = shared.Charge(maxDeviceNodes - y.NodesLeft())
	}
	var d *Device
	if err == nil {
		d, err = f.resolve(Machine{Part: naming.Valid, Region: func(string) bool { return false },
			Signal: func(string) (Signal, bool) { return Signal{}, false }}, true)
	}
	if err != nil {
		return nil, yamlfile.Refused(ErrInvalid, err, data)
	}
	return d, nil
}
