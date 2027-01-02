// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/snmpfile"
)

// The units are those of the physics of racks and halls: m3/min of air, l/min of coolant and water, C, K, W, W/K, J/K, V, Pa,
// kPa, l, mm and s. A reference to a thing is its name, a range taken apart; "" is the mains for a feed, and none elsewhere.

// File is what a plant's file comes to. Which racks and devices are there is in its Stands, if it says.
type File struct {
	Kinds   Kinds              `json:"kinds"`
	Feeds   map[string]Feed    `json:"feeds,omitempty"`
	PDUs    map[string]PDU     `json:"pdus,omitempty"`
	Loops   map[string]Loop    `json:"loops,omitempty"`
	Halls   map[string]Hall    `json:"halls,omitempty"`
	Capping map[string]Capping `json:"capping,omitempty"`
	Jobs    map[string]Job     `json:"jobs,omitempty"`
	Probes  map[string]Probe   `json:"probes,omitempty"`
	// SNMP are the tables that the kinds of PDUs name, by name.
	SNMP map[string]*snmpfile.Table `json:"snmp,omitempty"`
	// Stands is what the file says stands where, nil where it says nothing.
	Stands *Stands `json:"stands,omitempty"`
	// Filled are the numbers that the file leaves out, by their places, in order. They are nobody's, so they are invented.
	Filled []layoutfile.Filled `json:"filled,omitempty"`
	// Notices are what is allowed and is to be known, or probably a mistake.
	Notices []string `json:"-"`

	// lookup is what Read was given, by which With finds the devices and platforms that stand.
	lookup Lookup
}

// Kinds are the numbers of what the others name, by name.
type Kinds struct {
	Breakers    map[string]Breaker        `json:"breakers,omitempty"`
	PDUs        map[string]PDUKind        `json:"pdus,omitempty"`
	AirHandlers map[string]AirHandlerKind `json:"airHandlers,omitempty"`
	Loops       map[string]LoopKind       `json:"loops,omitempty"`
	UPS         map[string]UPSKind        `json:"ups,omitempty"`
	Capping     map[string]CappingKind    `json:"capping,omitempty"`
}

// Breaker is a trip curve: pairs of a load, as a part of the rating, and the seconds after which it opens.
type Breaker struct {
	From   string       `json:"from"`
	Points [][2]float64 `json:"points"`
	// TestedFrom is the least and the most steady load before the maker's tests.
	TestedFrom [2]float64 `json:"testedFrom"`
	RunsOn     string     `json:"runsOn"` // early or late
}

// PDUKind is a strip of outlets, with a breaker for all, or for each bank, or both. It has Outlets or Banks.
type PDUKind struct {
	From    string  `json:"from"`
	Breaker string  `json:"breaker,omitempty"`
	Rating  float64 `json:"rating,omitempty"`
	Volts   float64 `json:"volts,omitempty"` // between a line and neutral, 0 for none told
	Outlets int     `json:"outlets,omitempty"`
	Banks   []Bank  `json:"banks,omitempty"`
	// Manage is nil for a PDU that says nothing of how it is managed.
	Manage *Manage `json:"manage,omitempty"`
}

// Manage is what a kind of PDU says of itself to those who manage it.
type Manage struct {
	Maker      string `json:"maker,omitempty"`
	Model      string `json:"model,omitempty"`
	PartNumber string `json:"partNumber,omitempty"`
	Firmware   string `json:"firmware,omitempty"`
	OutletType string `json:"outletType,omitempty"`
	// Switched says whether its outlets switch, and CycleSeconds is how long one that is power-cycled stays off.
	Switched     bool    `json:"switched"`
	CycleSeconds float64 `json:"cycleSeconds,omitempty"`
	// SNMP names a table of the plant's SNMP, empty for none.
	SNMP string `json:"snmp,omitempty"`
}

// Bank is some outlets behind one breaker. Outlets are numbered from 1, bank by bank.
type Bank struct {
	Breaker string  `json:"breaker,omitempty"`
	Rating  float64 `json:"rating,omitempty"`
	Outlets int     `json:"outlets"`
	Line    string  `json:"line,omitempty"`
}

// AirHandlerKind is a fan with a coil.
type AirHandlerKind struct {
	From string `json:"from"`
	// Flow is at full speed, and Standing what passes it at 1 Pa while it stands.
	Flow     float64              `json:"flow"`
	Standing float64              `json:"standing"`
	Fan      float64              `json:"fan"` // W at full speed
	Coil     layoutfile.Exchanger `json:"coil"`
	Passes   float64              `json:"passes"` // water at 1 kPa, on a loop
	// Stores is the J/K of the coil's metal and the water in it. Where a file leaves it out it is CoilSeconds times the coil's
	// UA, to a whole number, and is invented.
	Stores float64 `json:"stores"`
	// Ramp is the seconds that its fan takes from standing to full speed, and back.
	Ramp float64 `json:"ramp"`
	// Draws and Blows are the mm above the floor that the racks stand on at which it draws air in and blows it out. They count
	// only in a hall without a ceiling, and without a floor.
	Draws float64 `json:"draws"`
	Blows float64 `json:"blows"`
}

// CoilSeconds is by what the store of a coil that a file leaves out goes: s of its UA, W/K.
const CoilSeconds = 60

// LoopKind is what drives and cools a loop. It has an Exchanger or Chillers.
type LoopKind struct {
	From      string                `json:"from"`
	Coolant   string                `json:"coolant"` // water or pg25
	Volume    float64               `json:"volume"`  // l
	Exponent  float64               `json:"exponent"`
	Pumps     int                   `json:"pumps"`
	InSeries  bool                  `json:"inSeries,omitempty"`
	Pump      Pump                  `json:"pump"`
	Unit      *layoutfile.Drop      `json:"unit,omitempty"`
	Common    *layoutfile.Drop      `json:"common,omitempty"`
	Exchanger *layoutfile.Exchanger `json:"exchanger,omitempty"`
	Passes    float64               `json:"passes"` // coolant at 1 kPa through the far side of the exchanger
	Chillers  *Chillers             `json:"chillers,omitempty"`
}

// Pump is one pump at full speed: its head in kPa without a flow, what that falls by at the flow At, and its watts.
type Pump struct {
	Head  float64 `json:"head"`
	Falls float64 `json:"falls"`
	At    float64 `json:"at"`
	Watts float64 `json:"watts"`
}

// Chillers are machines, all alike, that take heat out of a loop.
type Chillers struct {
	Number  int     `json:"number"`
	Watts   float64 `json:"watts"`
	COP     float64 `json:"cop"`
	Restart float64 `json:"restart"` // s
	Ramp    float64 `json:"ramp"`    // s from nothing to all, after Restart
}

// UPSKind is a UPS or a shelf of batteries.
type UPSKind struct {
	From          string       `json:"from"`
	Rated         float64      `json:"rated"`
	Efficiency    [][2]float64 `json:"efficiency,omitempty"`
	Runtimes      [][2]float64 `json:"runtimes"`           // a load and the seconds a full battery lasts at it
	Exponent      float64      `json:"exponent,omitempty"` // with one runtime, else 0
	Transfer      float64      `json:"transfer"`
	Charge        Charge       `json:"charge"`
	Limits        [][2]float64 `json:"limits,omitempty"`
	BatteryLimits [][2]float64 `json:"batteryLimits,omitempty"`
}

// Charge is how a battery is filled.
type Charge struct {
	Watts   float64 `json:"watts"`
	Seconds float64 `json:"seconds"`
	Knee    float64 `json:"knee"`
}

// CappingKind is how a program holds a limit. Cut, Target and Release are parts of that limit.
type CappingKind struct {
	From    string  `json:"from"`
	Cut     float64 `json:"cut"`
	Target  float64 `json:"target"`
	Release float64 `json:"release"`
	Window  float64 `json:"window"`
	Delay   float64 `json:"delay"`
	Hold    float64 `json:"hold"`
	Raise   float64 `json:"raise"`
}

// Feed carries power.
type Feed struct {
	From      string     `json:"from,omitempty"`
	On        string     `json:"on,omitempty"`
	Breaker   string     `json:"breaker,omitempty"`
	Rating    float64    `json:"rating,omitempty"`
	Line      string     `json:"line,omitempty"`
	Loss      *Loss      `json:"loss,omitempty"`
	UPS       string     `json:"ups,omitempty"`
	Transfer  *Transfer  `json:"transfer,omitempty"`
	Generator *Generator `json:"generator,omitempty"`
}

// Loss is what a transformer loses.
type Loss struct {
	Rated      float64      `json:"rated"`
	Efficiency [][2]float64 `json:"efficiency"`
}

// Transfer is a transfer switch.
type Transfer struct {
	Other   string  `json:"other"`
	Waits   float64 `json:"waits"`
	Gap     float64 `json:"gap"`
	Returns float64 `json:"returns"`
}

// Generator gives power Starts seconds after it is called for.
type Generator struct {
	Starts float64 `json:"starts"`
}

// PDU is one of a kind. It is a feed itself, as are its banks, as name/bank1, and its outlets, as name/5.
type PDU struct {
	Kind string `json:"kind"`
	On   string `json:"on,omitempty"`
	Line string `json:"line,omitempty"`
	// Serial and Label are what this one is known by, empty for none.
	Serial string `json:"serial,omitempty"`
	Label  string `json:"label,omitempty"`
}

// Water is what a facility gives.
type Water struct {
	Temperature float64 `json:"temperature"`
	Flow        float64 `json:"flow"`
}

// Loop is one of a kind, cooled by Water, by another Loop, or by the chillers of its kind.
type Loop struct {
	Kind  string  `json:"kind"`
	Water *Water  `json:"water,omitempty"`
	Loop  string  `json:"loop,omitempty"`
	Set   float64 `json:"set"`
	Hold  string  `json:"hold"` // speed, pressure or flow
	Held  float64 `json:"held"`
	// Running is how many pumps are to run.
	Running      int      `json:"running"`
	Feeds        []string `json:"feeds,omitempty"`        // of each pump, none for the mains
	ChillerFeeds []string `json:"chillerFeeds,omitempty"` // of each chiller
}

// Hall is what cools the air of a hall, which is laid out as halls/<Layout>.yaml.
type Hall struct {
	Layout      string                `json:"layout"`
	Push        float64               `json:"push"` // Pa
	DewPoint    float64               `json:"dewPoint"`
	AirHandlers map[string]AirHandler `json:"airHandlers,omitempty"`
	// Room is the layout as the roost has it, with all that the hall has room for. What stands there is for who says so: the
	// volume of an open aisle and which way a row is turned follow from that.
	Room *layoutfile.Hall `json:"-"`
}

// AirHandler is one of a kind, fed by a Loop or by Water.
type AirHandler struct {
	Kind  string  `json:"kind"`
	Set   float64 `json:"set"`
	Speed float64 `json:"speed"`
	Feed  string  `json:"feed,omitempty"`
	Loop  string  `json:"loop,omitempty"`
	Water *Water  `json:"water,omitempty"`
}

// Capping is one program that holds devices under a limit. Of names racks and devices.
type Capping struct {
	From  string   `json:"from,omitempty"`
	Kind  string   `json:"kind"`
	Feed  string   `json:"feed,omitempty"`
	Limit float64  `json:"limit"` // W, the rating of the feed where the file leaves it out
	Of    []string `json:"of,omitempty"`
	Floor *float64 `json:"floor,omitempty"`
	Most  *float64 `json:"most,omitempty"`
}

// Job is a load that goes up and down on devices, or on parts of them, at once.
type Job struct {
	From   string   `json:"from"`
	Of     []string `json:"of"`
	High   float64  `json:"high"`
	Low    float64  `json:"low"`
	Period float64  `json:"period"`
	Share  float64  `json:"share"`
}

// Probe reads a temperature, a pressure or a flow at one of a rack, a hall, an aisle, an air handler, a loop or a device.
type Probe struct {
	Rack       string     `json:"rack,omitempty"`
	Unit       int        `json:"unit,omitempty"`
	Offset     [3]float64 `json:"offset,omitzero"` // mm: to the right of one who looks at the front, away, and up
	Hall       string     `json:"hall,omitempty"`
	Aisle      string     `json:"aisle,omitempty"`      // hall/aisle
	AirHandler string     `json:"airHandler,omitempty"` // hall/name
	Loop       string     `json:"loop,omitempty"`
	Device     string     `json:"device,omitempty"` // as a unit of the plant is named
	Side       string     `json:"side,omitempty"`
	Feed       string     `json:"feed,omitempty"`
	// Reads is temperature, pressure or flow. Lag and Error are of what is read: C, Pa against the open room, or m3/s.
	Reads string  `json:"reads"`
	Lag   float64 `json:"lag"`
	Error float64 `json:"error"`
}
