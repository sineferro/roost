// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
)

// BootOverride takes the system's boot override and next boot; the lists are the values it takes, the defaults
// where not given. TargetAfterOnce is what the target shows once a boot has taken a one-time override, or a factory
// default any: none, the default, or keep, the target it had. Either way the next boot shows null.
type BootOverride struct {
	Modes           []string `yaml:"modes"`
	Enablements     []string `yaml:"enablements"`
	TargetAfterOnce string   `yaml:"targetAfterOnce"`
}

// The words of TargetAfterOnce; "" takes the first.
var onceTargets = []string{"", "none", "keep"}

func (o *BootOverride) check() error {
	return cmp.Or(texts("modes", o.Modes), texts("enablements", o.Enablements),
		word("/targetAfterOnce", o.TargetAfterOnce, onceTargets))
}

// BootOrder takes the system's boot order, a permutation of its boot options.
type BootOrder struct {
	// Settings is the path of the resource of the system's pending settings, which may start with `{system}`, where the order
	// is taken too, for a system that takes it there: a write of it at `/Boot/BootOrder` waits for the next POST, and the
	// system shows it from then. The capture must hold the resource, and its `Allow` must have PATCH where it gives one;
	// without one a PATCH of it is answered 405.
	Settings string `yaml:"settings,omitempty"`
}

func (o *BootOrder) check() error {
	return cmp.Or(pathAt("/settings", o.Settings, false), refuse(o.Settings == "{system}", "/settings", "the system itself"))
}

// MirroredBootOrder is a resource that holds the boot order and mode as its own list of entries, written at Pointer
// and ModePointer and shown at the show pointers, those written where none is given; no mode is taken where no
// ModePointer is. An entry names a boot option by its device, the text after DeviceAfter in the entry, found in the
// option's display name; with none, an entry names no option.
type MirroredBootOrder struct {
	Resource        string   `yaml:"resource"`
	Pointer         string   `yaml:"pointer"`
	ModePointer     string   `yaml:"modePointer"`
	ShowPointer     string   `yaml:"showPointer"`
	ShowModePointer string   `yaml:"showModePointer"`
	Modes           []string `yaml:"modes"`
	DeviceAfter     string   `yaml:"deviceAfter"`
}

func (m *MirroredBootOrder) check() error {
	return cmp.Or(pathAt("/resource", m.Resource, true), pointerAt("/pointer", m.Pointer, true),
		pointerAt("/modePointer", m.ModePointer, false), pointerAt("/showPointer", m.ShowPointer, false),
		pointerAt("/showModePointer", m.ShowModePointer, false),
		refuse(m.ModePointer != "" && len(m.Modes) == 0, "/modes", "none, beside a modePointer"), texts("modes", m.Modes),
		refuse(len(m.DeviceAfter) > maxCapValue, "/deviceAfter", "over 512 bytes"))
}

// PostCode shows the host's post code at Pointer of Resource: Off while it is off, Init through its POST states in
// turn, and the captured code once it has booted.
type PostCode struct {
	Resource string   `yaml:"resource"`
	Pointer  string   `yaml:"pointer"`
	Off      string   `yaml:"off"`
	Init     []string `yaml:"init"`
}

func (p *PostCode) check() error {
	return cmp.Or(pathAt("/resource", p.Resource, true), pointerAt("/pointer", p.Pointer, true),
		refuse(!value(p.Off), "/off", noValue), refuse(len(p.Init) == 0, "/init", "no code"), texts("init", p.Init))
}
