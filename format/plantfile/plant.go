// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/platform/physics"
)

// Plant is a plant resolved: a file, what stands where, and all that both name, as one plain value that JSON carries. Its
// names are written out, every reference is to something in it, and an outlet of a PDU is named by number.
type Plant struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	// Outside is as of Stands.
	Outside bool                 `json:"outside,omitempty"`
	Kinds   Kinds                `json:"kinds"`
	Feeds   map[string]Feed      `json:"feeds,omitempty"`
	PDUs    map[string]PDU       `json:"pdus,omitempty"`
	Loops   map[string]PlantLoop `json:"loops,omitempty"`
	Halls   map[string]PlantHall `json:"halls,omitempty"`
	Capping map[string]Capping   `json:"capping,omitempty"`
	Jobs    map[string]Job       `json:"jobs,omitempty"`
	Probes  map[string]Probe     `json:"probes,omitempty"`
	// SNMP are the tables that the kinds of PDUs name, by name.
	SNMP   map[string]*snmpfile.Table `json:"snmp,omitempty"`
	Stands map[string]PlacedRack      `json:"stands,omitempty"`
	// Units are the things that draw power: what is in a filled slot as rack/slot, and what stands in no rack by its name.
	Units map[string]Unit `json:"units,omitempty"`
	// Racks are the files of racks that the Stands are of, each once, by name.
	Racks map[string]*layoutfile.Rack `json:"racks,omitempty"`
	// Platforms and Devices are the physics that the Units are of, each once, by name.
	Platforms map[string]*physics.Device `json:"platforms,omitempty"`
	Devices   map[string]*physics.Device `json:"devices,omitempty"`
	Filled    []layoutfile.Filled        `json:"filled,omitempty"`
	// Notices are what is allowed in what stands, and probably a mistake.
	Notices []string `json:"-"`
}

// Physics is what the Unit u of the plant is made of.
func (p *Plant) Physics(u Unit) *physics.Device {
	if u.Platform != "" {
		return p.Platforms[u.Platform]
	}
	return p.Devices[u.Device]
}

// PlantLoop is a loop and what it is to what stands. Its Feeds are those of the units that its pumps are in, if From names any.
type PlantLoop struct {
	Loop
	From   []string `json:"from,omitempty"`
	Serves []string `json:"serves,omitempty"`
}

// PlantHall is a hall of the plant. Room has the stands of the racks that are there and no others, and an open aisle in its
// physics is as large as those make it, and holds what the units that are there make it hold.
type PlantHall struct {
	Layout      string                `json:"layout"`
	Push        float64               `json:"push"`
	DewPoint    float64               `json:"dewPoint"`
	AirHandlers map[string]AirHandler `json:"airHandlers,omitempty"`
	Room        *layoutfile.Hall      `json:"room"`
	Pods        []PlantPod            `json:"pods,omitempty"`
}

// PlantPod is a pod of a hall, its rows or its racks as the layout has them.
type PlantPod struct {
	Name  string   `json:"name"`
	Rows  []string `json:"rows,omitempty"`
	Aisle string   `json:"aisle,omitempty"`
	Racks []string `json:"racks,omitempty"`
}

// PlacedRack is a rack that stands in a hall, at a stand of its Room. Rack names its file.
type PlacedRack struct {
	Hall     string `json:"hall"`
	Row      string `json:"row"`
	Number   int    `json:"number"`
	Rack     string `json:"rack"`
	DoorLoop string `json:"doorLoop,omitempty"`
	DoorFeed string `json:"doorFeed,omitempty"` // of the fans of the door
}

// Unit is a thing that draws power. It has a Platform or a Device.
type Unit struct {
	Rack     string `json:"rack,omitempty"`
	Slot     string `json:"slot,omitempty"`
	Platform string `json:"platform,omitempty"`
	Device   string `json:"device,omitempty"`
	// Feeds are by cord, "" for the mains.
	Feeds []string `json:"feeds"`
	// Loops are those of its circuits of coolant, one each and in their order.
	Loops []string           `json:"loops,omitempty"`
	Load  float64            `json:"load"`
	Loads map[string]float64 `json:"loads,omitempty"`
	// In is the hall that a unit of no rack stands in, and Air the C of what it breathes where it is in none.
	In  string   `json:"in,omitempty"`
	Air *float64 `json:"air,omitempty"`
}
