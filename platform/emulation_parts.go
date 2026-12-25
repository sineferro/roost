// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"maps"
	"path"
	"slices"
)

// The kinds of part a recipe puts on a bus.
const (
	PartSensor = "sensor"
	PartEEPROM = "eeprom"
	PartCPLD   = "cpld"
	PartClock  = "clock"
	PartPMBus  = "pmbus"
	PartPLDM   = "pldm"
	// PartCPLDConfig also answers three addresses up, where a write resets it.
	PartCPLDConfig = "cpld-config"
)

// RecipeI2C is a part that a simulator plays on a bus of the board, at an address of it. Which chips it can play is the
// simulator's to say. The kind says which of the other keys the part takes: a sensor of the LM75 kind reads a signal; an
// EEPROM of the 24C kind, of Size bytes, holds the FRU device of that id in the controller's IPMI; a CPLD is a file of
// registers, each reading one fact of the machine; a clock is the real-time clock chip Chip, which tells the controller's
// time; a pmbus is the power part Chip of the component Of, which reads the signals of Signals; a pldm part is a firmware
// device over MCTP, which writes to the controller at Controller and updates Firmware of the part Of, which the controller
// must flash; a CPLD's configuration port is that of the chip Chip, whose design is the Firmware of the part Of. A register
// file with an Of answers only while that part's configuration port holds a design. Mux puts any of them behind a
// multiplexer of the bus.
type RecipeI2C struct {
	Bus       string           `yaml:"bus"`
	Address   int              `yaml:"address"`
	Kind      string           `yaml:"kind"`
	Signal    string           `yaml:"signal,omitempty"`
	Size      Size             `yaml:"size,omitempty"`
	FRU       *uint8           `yaml:"fru,omitempty"`
	Registers []RecipeRegister `yaml:"registers,omitempty"`
	Chip      string           `yaml:"chip,omitempty"`
	Of        string           `yaml:"of,omitempty"`
	// Signals names the signal each reading of a PMBus part takes, by the reading's name.
	Signals map[string]string `yaml:"signals,omitempty"`
	Shunt   int               `yaml:"shunt,omitempty"`
	Mux     *RecipeMux        `yaml:"mux,omitempty"`

	// The keys of a PLDM firmware device: the address of the controller it writes to, the firmware of Of it updates, and the
	// enterprise number, UUID and component identifier it tells of itself.
	Controller int    `yaml:"controller,omitempty"`
	Firmware   string `yaml:"firmware,omitempty"`
	IANA       uint32 `yaml:"iana,omitempty"`
	UUID       string `yaml:"uuid,omitempty"`
	Component  uint16 `yaml:"component,omitempty"`
}

// RecipeMux is a multiplexer of the board's between a part and its bus: the address of the multiplexer on the bus, and the
// channel the part is on.
type RecipeMux struct {
	Address int  `yaml:"address"`
	Channel *int `yaml:"channel"`
}

// The facts a register reads.
const (
	ReadsPresence = "presence"
	ReadsPower    = "power"
	ReadsVersion  = "version"
)

// RecipeRegister is a register of a CPLD and what its byte is: 1 where the part Of is there; 1 where the part or computer Of has
// power and 0 where it has not; or the Field-th number of the version of the Firmware active in the part Of, counted from 0, and
// 0 where the version has no such number or it is over 255.
type RecipeRegister struct {
	At       int    `yaml:"at"`
	Reads    string `yaml:"reads"`
	Of       string `yaml:"of"`
	Firmware string `yaml:"firmware,omitempty"`
	Field    int    `yaml:"field,omitempty"`
}

// eepromSizes are the sizes of the 24C parts that take one address of their bus.
var eepromSizes = []Size{128, 256, 4 << 10, 8 << 10, 16 << 10, 32 << 10, 64 << 10}

const maxShunt = 10000 // micro-ohms

// mayTake is the key that a part of the kind has or leaves out, as its chip or its board has it.
var mayTake = map[string]string{PartCPLD: "of", PartPMBus: "shunt"}

// part checks a part of an i2c entry: its kind and the keys that kind takes, and no other. A chip is held to the form of a
// name alone, and what only some chips of a kind take is no refusal here.
func (c emuCheck) part(at string, x RecipeI2C) error {
	has := map[string]bool{"signal": x.Signal != "", "size": x.Size != 0, "fru": x.FRU != nil, "registers": len(x.Registers) > 0,
		"chip": x.Chip != "", "of": x.Of != "", "signals": x.Signals != nil, "shunt": x.Shunt != 0,
		"controller": x.Controller != 0, "firmware": x.Firmware != "", "iana": x.IANA != 0, "uuid": x.UUID != "",
		"component": x.Component != 0}
	takes := map[string][]string{PartSensor: {"signal"}, PartEEPROM: {"size", "fru"}, PartCPLD: {"registers"},
		PartClock: {"chip"}, PartPMBus: {"chip", "of", "signals"},
		PartPLDM: {"controller", "of", "firmware", "iana", "uuid", "component"}, PartCPLDConfig: {"chip", "of", "firmware"},
	}[x.Kind]
	switch {
	case x.Kind == "":
		return c.bad(at+"/kind", "a part without its kind, which every part of i2c has: "+
			"sensor, eeprom, cpld, cpld-config, clock, pmbus or pldm")
	case takes == nil:
		return c.bad(at+"/kind", "a part that is none of sensor, eeprom, cpld, cpld-config, clock, pmbus and pldm")
	}
	for _, key := range []string{"signal", "size", "fru", "registers", "chip", "of", "signals", "shunt", "controller", "firmware",
		"iana", "uuid", "component"} {
		switch {
		case slices.Contains(takes, key) && !has[key]:
			return c.bad(at+"/"+key, "a "+x.Kind+" without it")
		case !slices.Contains(takes, key) && has[key] && key != mayTake[x.Kind]:
			return c.bad(at+"/"+key, "a key that a "+x.Kind+" has not")
		}
	}
	if has["chip"] && !passName.MatchString(x.Chip) {
		return c.bad(at+"/chip", "a chip name outside the allowed form")
	}
	switch x.Kind {
	case PartSensor:
		if _, ok := c.hw.Signals[x.Signal]; !ok {
			return c.ref(at+"/signal", "a signal the hardware does not have")
		}
	case PartEEPROM:
		if !slices.Contains(eepromSizes, x.Size) {
			return c.bad(at+"/size", "a size that no 24C part of one address has")
		}
	case PartCPLDConfig:
		part, ok := c.hw.Components[x.Of]
		switch {
		case !ok:
			return c.ref(at+"/of", "a part the hardware does not have")
		case !slices.Contains(part.Firmware, x.Firmware):
			return c.ref(at+"/firmware", "firmware the part does not have")
		}
	case PartCPLD:
		return c.registers(at+"/registers", x.Registers)
	case PartPMBus:
		return c.power(at, x)
	case PartPLDM:
		return c.firmwareDevice(at, x)
	}
	return nil
}

// power checks a PMBus part: the component it is, which has power of its own, its signals and its shunt.
func (c emuCheck) power(at string, x RecipeI2C) error {
	if _, ok := c.hw.Components[x.Of]; !ok || !slices.Contains(c.hw.Statechart[x.Of].Regions, "power") {
		return c.ref(at+"/of", "a part the hardware does not have, or one with no power")
	}
	if x.Shunt < 0 || x.Shunt > maxShunt {
		return c.bad(at+"/shunt", "a shunt outside 1 to 10000 micro-ohms")
	}
	for _, r := range slices.Sorted(maps.Keys(x.Signals)) {
		if !passName.MatchString(r) {
			return c.bad(at+"/signals", "a reading's name outside the allowed form")
		}
		if _, known := c.hw.Signals[x.Signals[r]]; !known {
			return c.ref(at+"/signals/"+r, "a signal the hardware does not have")
		}
	}
	return nil
}

// firmwareDevice checks the part that a PLDM firmware device updates: it has that firmware, and the controller, which hands
// the images on, flashes it.
func (c emuCheck) firmwareDevice(at string, x RecipeI2C) error {
	part, ok := c.hw.Components[x.Of]
	switch {
	case !ok:
		return c.ref(at+"/of", "a part the hardware does not have")
	case !slices.Contains(part.Firmware, x.Firmware):
		return c.ref(at+"/firmware", "firmware the part does not have")
	case !slices.ContainsFunc(c.hw.Wiring[c.controller].Flash, func(p string) bool { ok, _ := path.Match(p, x.Of); return ok }):
		return c.ref(at+"/of", "a part the controller does not flash")
	case !uuid.MatchString(x.UUID):
		return c.bad(at+"/uuid", "a UUID that is not 36 characters of lowercase hexadecimal in groups")
	}
	return nil
}

// registers checks the registers of a CPLD: their places, what each reads, and the part it reads of.
func (c emuCheck) registers(at string, regs []RecipeRegister) error {
	seen := map[int]bool{}
	for j, g := range regs {
		gat := fmt.Sprintf("%s/%d", at, j)
		if g.At < 0 || g.At > 255 || seen[g.At] {
			return c.bad(gat+"/at", "a place outside 0 to 255 or in use")
		}
		seen[g.At] = true
		_, part := c.hw.Components[g.Of]
		_, computer := c.hw.Computers[g.Of]
		switch g.Reads {
		case ReadsPresence, ReadsVersion:
			if !part {
				return c.ref(gat+"/of", "a part the hardware does not have")
			}
		case ReadsPower:
			if !slices.Contains(c.hw.Statechart[g.Of].Regions, "power") || !part && !computer {
				return c.ref(gat+"/of", "a part or computer with no power")
			}
		default:
			return c.bad(gat+"/reads", "a read that is none of presence, power and version")
		}
		switch {
		case g.Reads != ReadsVersion && g.Firmware != "":
			return c.bad(gat+"/firmware", "a key that only a version has")
		case g.Reads != ReadsVersion && g.Field != 0:
			return c.bad(gat+"/field", "a key that only a version has")
		case g.Reads != ReadsVersion:
		case g.Firmware == "":
			return c.bad(gat+"/firmware", "a version without the firmware")
		case !slices.Contains(c.hw.Components[g.Of].Firmware, g.Firmware):
			return c.ref(gat+"/firmware", "firmware the part does not have")
		case g.Field < 0 || g.Field > 3:
			return c.bad(gat+"/field", "a number outside 0 to 3")
		}
	}
	return nil
}
