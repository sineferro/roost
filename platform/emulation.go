// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// Emulation is the file that says how a controller's own firmware image is run in an emulator: one recipe for each
// firmware level it holds for. It states what the emulator is given; whether an image boots by it only a run can tell.
type Emulation struct {
	Header  `yaml:",inline"`
	Recipes []Recipe `yaml:"recipes"`
}

// For is the recipe that holds for level: the one that lists it, else the one that lists no level.
func (e *Emulation) For(level string) (*Recipe, bool) {
	i := e.at(level)
	if i < 0 {
		return nil, false
	}
	return &e.Recipes[i], true
}

// at is the place of the recipe that holds for level, or -1.
func (e *Emulation) at(level string) int {
	open := -1
	for i, r := range e.Recipes {
		if len(r.Levels) == 0 {
			open = i
		} else if slices.Contains(r.Levels, level) {
			return i
		}
	}
	return open
}

// Recipe is how one controller is run at the levels it holds for. Levels left out means every level of the controller.
type Recipe struct {
	Levels      []string         `yaml:"levels,omitempty"`
	Images      []RecipeImage    `yaml:"images,omitempty"`
	Machine     RecipeMachine    `yaml:"machine"`
	Globals     map[string]Value `yaml:"globals,omitempty"`
	Devices     []RecipeDevice   `yaml:"devices,omitempty"`
	Storage     []RecipeStorage  `yaml:"storage"`
	Environment *RecipeEnv       `yaml:"environment,omitempty"`
	Network     []RecipePort     `yaml:"network"`
	Links       []RecipeLink     `yaml:"links,omitempty"`
	Lines       map[string]Line  `yaml:"lines,omitempty"`
	LineOrder   []string         `yaml:"-"` // the keys of Lines in the order the file gives them
	KCS         int              `yaml:"kcs,omitempty"`
	SSIF        *RecipeSSIF      `yaml:"ssif,omitempty"`
	PostCodes   bool             `yaml:"post-codes,omitempty"` // whether the firmware watches the host's port 80h
	ESPI        *RecipeESPI      `yaml:"espi,omitempty"`
	Console     string           `yaml:"console,omitempty"`
	I2C         []RecipeI2C      `yaml:"i2c,omitempty"`
	ADC         []RecipeADC      `yaml:"adc,omitempty"`
	Clock       *RecipeClock     `yaml:"clock,omitempty"`
	Ready       RecipeReady      `yaml:"ready,omitempty"`
	USB         *RecipeUSB       `yaml:"usb,omitempty"`
}

// RecipeUSB is the firmware's virtual USB hub, by its QOM path, the emulator's device that joins the hub to the controller
// it is exported on, and how many ports of it are exported toward the host.
type RecipeUSB struct {
	Hub    string `yaml:"hub"`
	Driver string `yaml:"driver"`
	Ports  int    `yaml:"ports"`
}

// RecipeClock is where the controller keeps its date: the layout of its real-time clock's registers, and their address.
type RecipeClock struct {
	RTC string `yaml:"rtc"`
	At  uint32 `yaml:"at"`
}

// RecipeImage is an image a recipe was tried with, by the SHA-256 of its bytes.
type RecipeImage struct {
	SHA256 string `yaml:"sha256"`
}

// RecipeMachine is the emulated machine: its type, its options and its memory.
type RecipeMachine struct {
	Type    string           `yaml:"type"`
	Options map[string]Value `yaml:"options,omitempty"`
	Memory  Size             `yaml:"memory,omitempty"`
}

// RecipeDevice is a device added to the emulated machine, at an address of its bus where it has one.
type RecipeDevice struct {
	Driver  string           `yaml:"driver"`
	Bus     string           `yaml:"bus"`
	Address int              `yaml:"address,omitempty"`
	Options map[string]Value `yaml:"options,omitempty"`
}

// RecipeEnv is the boot environment kept in the boot flash: where, how large, and the variables the file sets, in order.
// Replace has a region that holds no readable environment written over, and Defaults are what the variables are set over
// where the region is written from nothing.
type RecipeEnv struct {
	At       Size            `yaml:"at"`
	Size     Size            `yaml:"size"`
	Replace  bool            `yaml:"replace,omitempty"`
	Defaults *RecipeDefaults `yaml:"defaults,omitempty"`
	Set      EnvSet          `yaml:"set"`
}

// RecipeDefaults is where the image holds its boot loader's built-in variables: each name=value and a zero byte, an empty one
// to end them.
type RecipeDefaults struct {
	At   Size `yaml:"at"`
	Size Size `yaml:"size"`
}

// RecipePort is a network port, given to the emulator's network cards in the order listed; Serves marks the port the
// controller's Redfish service is forwarded to.
type RecipePort struct {
	Port   string `yaml:"port"`
	Serves bool   `yaml:"serves,omitempty"`
}

// RecipeLink is a link to another controller of the topology: a device of the emulator on a bus, and the network behind it.
type RecipeLink struct {
	To      string           `yaml:"to"`
	As      string           `yaml:"as"`
	Bus     string           `yaml:"bus"`
	Options map[string]Value `yaml:"options,omitempty"`
	Net     string           `yaml:"net"`
	Peer    string           `yaml:"peer"`
	// Port is the port of the peer that the link reaches, 80 where left out.
	Port int `yaml:"port,omitempty"`
}

// Line is a signal line of the controller, by the pin it is on, which level is its active one, an optional note, and how long
// it waits to change: after the line set before it in the same change, or after the change where it is the first. Mode is
// for the power line alone: left out, the firmware's assertion is a press of a button, and LineLevel has the line a level
// that the computer's power follows.
type Line struct {
	Pin    string    `yaml:"pin"`
	Active string    `yaml:"active"`
	Name   string    `yaml:"name,omitempty"`
	Delay  LineDelay `yaml:"delay,omitempty"`
	Mode   string    `yaml:"mode,omitempty"`
}

// LineLevel is the one mode a line may state.
const LineLevel = "level"

// LineDelay is how long a line waits before it is asserted, and before it is released.
type LineDelay struct {
	Assert   time.Duration `yaml:"assert,omitempty"`
	Deassert time.Duration `yaml:"deassert,omitempty"`
}

// LineKeys is the keys of Lines in the order the file gives them; those it does not give, as in a recipe a program built, follow
// in the order of their names.
func (r *Recipe) LineKeys() []string {
	keys := slices.Sorted(maps.Keys(r.Lines))
	at := func(k string) int {
		if i := slices.Index(r.LineOrder, k); i >= 0 {
			return i
		}
		return len(r.LineOrder)
	}
	slices.SortStableFunc(keys, func(a, b string) int { return cmp.Compare(at(a), at(b)) })
	return keys
}

// RecipeSSIF is where the firmware takes IPMI over SMBus as a target: the board's bus it is on, and its address there.
type RecipeSSIF struct {
	Bus     string `yaml:"bus"`
	Address int    `yaml:"address"`
}

// RecipeESPI says that the controller is wired to the host's chipset by an eSPI bus. Temperature is the signal of the
// hardware that the chipset answers with when the firmware asks it for its temperature; without one it has no reading. Flash
// is the chipset's own flash, which the firmware reaches over the bus; without one there is none for it.
type RecipeESPI struct {
	Temperature string           `yaml:"temperature,omitempty"`
	Flash       *RecipeESPIFlash `yaml:"flash,omitempty"`
}

// RecipeESPIFlash is a flash of the host's chipset: its size, and the part whose own it is, as a drive with holds is one.
type RecipeESPIFlash struct {
	Size  Size        `yaml:"size"`
	Holds RecipeHolds `yaml:"holds"`
}

// RecipeReady is how long a start may take to answer before it is told as not ready.
type RecipeReady struct {
	Within time.Duration `yaml:"within,omitempty"`
}
