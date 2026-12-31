// SPDX-License-Identifier: BSD-3-Clause

// Package physics reads the block physics of a hardware file: the numbers by which a simulator works out what a machine draws and
// how warm it gets, and the signals that go into that and come out of it. It works out nothing itself. It holds the block to the
// names, the units and the ranges that a model of a device takes, and hands it over as plain data in SI units, with a number for
// all that the file leaves out.
package physics

import (
	"errors"

	"github.com/sineferro/roost/format/layoutfile"
)

var (
	// ErrInvalid is a block that describes no device.
	ErrInvalid = errors.New("is not valid physics")
	// ErrReference is a block that names what the machine does not have.
	ErrReference = errors.New("is physics of something that does not exist")
)

// The numbers for what a file leaves out and for which 0 would be a claim. All others are 0 then, but for those that the keys of
// the reference say otherwise of.
const (
	airExponent   = 0.33 // of the flow in what a body passes to air through fins
	airLine       = 0.6  // how straight a flow of air falls with the pressure
	clockExponent = 2    // of the clock in what a load draws
)

// The words for what a signal is told, under tells. Each is of the device, a stream, a part, a mover, a supply or a feed.
const (
	Temperature = "temperature" // C, of a part or a supply, where its sensor is
	Inlet       = "inlet"       // C, of what comes to a part or a supply
	Outlet      = "outlet"      // C, of a stream where it leaves
	Flow        = "flow"        // m3/min of a stream of air, l/min of a coolant
	Power       = "power"       // W, what a part or a mover draws
	Clock       = "clock"       // 0 to 1, of a part under a cap
	Rotation    = "rotation"    // revolutions per minute of a mover
	Draw        = "draw"        // W, what the device or a supply takes, or a feed gives
	Given       = "given"       // W, what a supply gives
	Load        = "load"        // what a supply gives as a part of its rating
	Heat        = "heat"        // W, into a coolant
	Passes      = "passes"      // l/min at 1 kPa, of a circuit as far as it is open
	Exhaust     = "exhaust"     // W, the heat that leaves the device with its air
	Shed        = "shed"        // W, the heat that goes into the air around it by any other way
	Speed       = "speed"       // the free flow of the device's air as a part of the full one
)

// The words that each may be told by.
var (
	DeviceWords  = []string{Draw, Exhaust, Shed, Speed}
	AirWords     = []string{Flow, Outlet}
	CoolantWords = []string{Flow, Outlet, Heat, Passes}
	PartWords    = []string{Temperature, Inlet, Power, Clock}
	MoverWords   = []string{Rotation, Power}
	SupplyWords  = []string{Temperature, Inlet, Draw, Given, Load}
	FeedWords    = []string{Draw}
)

// Source says where the numbers of something come from.
type Source struct {
	// From is one of layoutfile.FromWords, for all numbers that the file states.
	From string
	// Filled are the keys, sorted, of the numbers that the file leaves out. Those here are nobody's, so they are invented.
	Filled []string
}

// Device is what a Block comes to. All of it goes by name, and the numbers in Stages and Feed are places in the lists here. A
// signal is "" where the file names none, and a map Tells has the signal that is told each of the words above.
type Device struct {
	From, After string
	Air         Air
	Coolant     []Coolant // circuits, each on its own
	Parts       []Part
	Movers      []Mover
	Supplies    []Supply // none if the device draws from one feed without loss
	Feeds       []Feed   // at least one
	Tells       map[string]string
	// Notices are what is allowed and is to be known, or probably a mistake.
	Notices []string
}

// Air is all of the air of a device.
type Air struct {
	Source
	// Inlet is what its parts breathe, in C, and Sensor the input that is told what a sensor at the inlet sees of it.
	Inlet, Sensor string
	// Flow is the input of the flow that passes, in m3/min. Until it is given one, and without it, the device's own movers say.
	Flow    string
	Line    float64
	Streams []Stream // side by side
	// Face is how a room moves air through the device, nil where the file does not know.
	Face *Face
}

// Face is how the flow of air through a device follows the pressure around it.
type Face struct {
	Intake, Total Passage // the same where the file has one
	Misreads      float64
}

// Passage is a flow against a pressure.
type Passage struct {
	Full  float64 // m3/s
	Stops float64 // Pa
	Line  float64
}

// Stream is air or a coolant that goes past the stages of a device one after the other.
type Stream struct {
	Source
	Name                                     string
	Full                                     float64 // m3/s
	Exponent, Walls, Chassis, Hole, Capacity float64 // Capacity in J/(m3 K), 0 for air
	Stages                                   []Stage
	Tells                                    map[string]string
}

// Coolant is a circuit.
type Coolant struct {
	Stream
	Passes float64 // m3/s at 1 kPa
	// Inlet is in C, Open from 0 to 1. Flow is an input in l/min. Until it is given one the movers of the circuit say; one with
	// none has what the input starts at.
	Inlet, Flow, Open string
}

// Stage is what stands side by side in a stream.
type Stage struct {
	Movers          []int
	Parts, Supplies []Place
	Mixes           float64
}

// Place is where a part or a supply stands.
type Place struct {
	Index  int
	Share  float64 // of the stream
	Behind []int   // the movers whose flow it gets first
}

// Body is what stores heat. The zero value stores none.
type Body struct {
	Stores        float64 // J/K
	Within        float64 // K/W
	Passes, ToAir float64 // W/K
}

// Part is what draws power and warms.
type Part struct {
	Source
	Name             string
	Idle, Busy       float64 // W; 0 and 1 for a part whose Load is its draw in watts
	Ready, Lowest    float64 // W
	ClockExponent    float64
	Leaks, LeaksFrom float64 // W/K, C
	Body             Body
	Load, Cap, Job   string // 0 to 1, or W where Busy is 1 by a draw; W; not 0 while work is set up on it
	Foul             string // by how much dirt multiplies the resistances of Body, but that to the air: 1 for a clean one
	While            string // the region that has to be on, "" for the part's own power
	Tells            map[string]string
}

// Mover is a fan or a pump.
type Mover struct {
	Source
	Name           string
	Still, Turning float64 // W
	Rotation       float64 // revolutions per minute at full speed
	Speed          string  // 0 to 1; "" for one that always turns at full speed
	While          string  // as that of a Part
	Tells          map[string]string
}

// Supply is a power supply.
type Supply struct {
	Source
	Name  string
	Feed  int
	Rated float64 // W
	// Loss is what it loses as a part of its rating, at none of it, for all of it and for the square of that; where Efficiency
	// has points it is zero.
	Loss       [3]float64
	Efficiency []Point
	Body       Body
	Tells      map[string]string
}

// Point is what is given of what is drawn at a part of the rating.
type Point struct{ Load, Efficiency float64 }

// Feed is where power comes from.
type Feed struct {
	Source
	Name  string // that of its source, "" where the machine has none or several that no supply tells apart
	Share float64
	Tells map[string]string
}

// Machine is what a block is held to.
type Machine struct {
	Part   func(name string) bool
	Signal func(id string) (Signal, bool)
	// Region says whether id is a region that is the power of something.
	Region func(id string) bool
	// Sources are the feeds from outside, sorted, and Feeds those that a part hangs on.
	Sources []string
	Feeds   func(part string) []string
	// Layout is nil where the tree has none.
	Layout *layoutfile.Machine
}

// Signal is what a block has to know of one.
type Signal struct {
	Kind   string // "" where the file does not say
	Input  bool
	Number bool // its definition is a plain number
	Value  bool // it can be read as one: no count, and none in exponent form
	// Least and Most are between what its definition has it.
	Least, Most float64
}
