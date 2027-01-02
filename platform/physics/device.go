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
	From string `json:"from"`
	// Filled are the keys, sorted, of the numbers that the file leaves out. Those here are nobody's, so they are invented.
	Filled []string `json:"filled"`
}

// Device is what a Block comes to. All of it goes by name, and the numbers in Stages and Feed are places in the lists here. A
// signal is "" where the file names none, and a map Tells has the signal that is told each of the words above.
type Device struct {
	From  string `json:"from"`
	After string `json:"after"`
	// Silent is true of a block that names no signal: the machine cannot tell, and who simulates it works out all of it.
	Silent   bool              `json:"silent"`
	Air      Air               `json:"air"`
	Coolant  []Coolant         `json:"coolant"` // circuits, each on its own
	Parts    []Part            `json:"parts"`
	Movers   []Mover           `json:"movers"`
	Supplies []Supply          `json:"supplies"` // none if the device draws from one feed without loss
	Feeds    []Feed            `json:"feeds"`    // at least one
	Tells    map[string]string `json:"tells"`
	// Notices are what is allowed and is to be known, or probably a mistake.
	Notices []string `json:"notices"`
}

// Air is all of the air of a device.
type Air struct {
	Source
	// Inlet is what its parts breathe, in C, and Sensor the input that is told what a sensor at the inlet sees of it.
	Inlet  string `json:"inlet"`
	Sensor string `json:"sensor"`
	// Flow is the input of the flow that passes, in m3/min. Until it is given one, and without it, the device's own movers say.
	Flow    string   `json:"flow"`
	Line    float64  `json:"line"`
	Streams []Stream `json:"streams"` // side by side
	// InletLimit is in C, above which a run says that the inlet is too warm; nil for none, and for a machine with signals.
	InletLimit *float64 `json:"inletLimit"`
	// Face is how a room moves air through the device, nil where the file does not know.
	Face *Face `json:"face"`
}

// Face is how the flow of air through a device follows the pressure around it.
type Face struct {
	// the same where the file has one
	Intake   Passage `json:"intake"`
	Total    Passage `json:"total"`
	Misreads float64 `json:"misreads"`
}

// Passage is a flow against a pressure.
type Passage struct {
	Full  float64 `json:"full"`  // m3/s
	Stops float64 `json:"stops"` // Pa
	Line  float64 `json:"line"`
}

// Stream is air or a coolant that goes past the stages of a device one after the other.
type Stream struct {
	Source
	Name     string            `json:"name"`
	Full     float64           `json:"full"` // m3/s
	Exponent float64           `json:"exponent"`
	Walls    float64           `json:"walls"`
	Chassis  float64           `json:"chassis"`
	Hole     float64           `json:"hole"`
	Capacity float64           `json:"capacity"` // J/(m3 K), 0 for air
	Stages   []Stage           `json:"past"`
	Tells    map[string]string `json:"tells"`
}

// Coolant is a circuit.
type Coolant struct {
	Stream
	Passes float64 `json:"passes"` // m3/s at 1 kPa
	// Inlet is in C, Open from 0 to 1. Flow is an input in l/min. Until it is given one the movers of the circuit say; one with
	// none has what the input starts at.
	Inlet string `json:"inlet"`
	Flow  string `json:"flow"`
	Open  string `json:"open"`
}

// Stage is what stands side by side in a stream.
type Stage struct {
	Movers   []int   `json:"movers"`
	Parts    []Place `json:"parts"`
	Supplies []Place `json:"supplies"`
	Mixes    float64 `json:"mixes"`
}

// Place is where a part or a supply stands.
type Place struct {
	Index  int     `json:"index"`
	Share  float64 `json:"share"`  // of the stream
	Behind []int   `json:"behind"` // the movers whose flow it gets first
}

// Body is what stores heat. The zero value stores none.
type Body struct {
	Stores float64 `json:"stores"` // J/K
	Within float64 `json:"within"` // K/W
	// W/K
	Passes float64 `json:"passes"`
	ToAir  float64 `json:"toAir"`
}

// Part is what draws power and warms.
type Part struct {
	Source
	Name string `json:"name"`
	// W; 0 and 1 for a part whose Load is its draw in watts
	Idle float64 `json:"idle"`
	Busy float64 `json:"busy"`
	// W
	Ready         float64 `json:"ready"`
	Lowest        float64 `json:"lowest"`
	ClockExponent float64 `json:"clockExponent"`
	// W/K, C
	Leaks     float64 `json:"leaks"`
	LeaksFrom float64 `json:"leaksFrom"`
	Body      Body    `json:"body"`
	// Die is in J/K, of the part alone where Body is of its sink: it stands within of Body away from it, and the sensor reads
	// it. 0 for a part whose sensor is where its body is.
	Die float64 `json:"die"`
	// 0 to 1, or W where Busy is 1 by a draw; W; not 0 while work is set up on it
	Load  string `json:"load"`
	Cap   string `json:"cap"`
	Job   string `json:"job"`
	Foul  string `json:"foul"`  // by how much dirt multiplies the resistances of Body, but that to the air: 1 for a clean one
	While string `json:"while"` // the region that has to be on, "" for the part's own power
	// Limit is in C of the sensor, above which a run says so; nil for none, and in a machine with signals.
	Limit *float64          `json:"limit"`
	Tells map[string]string `json:"tells"`
}

// Mover is a fan or a pump.
type Mover struct {
	Source
	Name string `json:"name"`
	// W
	Still    float64 `json:"still"`
	Turning  float64 `json:"turning"`
	Rotation float64 `json:"rotation"` // revolutions per minute at full speed
	Speed    string  `json:"speed"`    // 0 to 1; "" for one that no signal sets
	// Curve is what sets the speed of a mover with no Speed, nil for one with, and for one of a coolant that states none and
	// so always turns at full speed.
	Curve *Curve            `json:"curve"`
	While string            `json:"while"` // as that of a Part
	In    string            `json:"in"`    // the name of the supply that it is in, "" for none
	Tells map[string]string `json:"tells"`
}

// Curve is the speed of a mover by temperatures: the most that any of its lines wants. A line goes straight from point to
// point, and is flat outside them.
type Curve struct {
	// Inlet goes by what the device's sensor at the inlet shows, nil for a curve that does not.
	Inlet []CurvePoint `json:"inlet"`
	// Parts goes by the sensor of each part of Of, nil for a curve that does not, and where ByLimit is true.
	Parts []CurvePoint `json:"parts"`
	// ByLimit is true of a curve whose line for a part goes by that part's limit, which who simulates it draws.
	ByLimit bool     `json:"byLimit"`
	Of      []string `json:"of"`
	// Rises and Falls are how much of full speed the speed may go up and down in a second.
	Rises float64 `json:"rises"`
	Falls float64 `json:"falls"`
}

// CurvePoint is a speed at a temperature, in C and from 0 to 1.
type CurvePoint struct {
	Temperature float64 `json:"temperature"`
	Speed       float64 `json:"speed"`
}

// Supply is a power supply.
type Supply struct {
	Source
	Name  string  `json:"name"`
	Feed  int     `json:"feed"`
	Rated float64 `json:"rated"` // W
	// Loss is what it loses as a part of its rating, at none of it, for all of it and for the square of that; where Efficiency
	// has points it is zero.
	Loss       [3]float64 `json:"loss"`
	Efficiency []Point    `json:"efficiency"`
	Body       Body       `json:"body"`
	// Limits are the means of the load, as a part of the rating, above which it goes off; none for one that never does.
	Limits []Trip `json:"limits"`
	// Retries is how often it comes on again by itself, -1 for always, RetryAfter the seconds that it is off before that, and
	// Forgets the seconds on after which the retries are counted anew, 0 for never.
	Retries    int     `json:"retries"`
	RetryAfter float64 `json:"retryAfter"`
	Forgets    float64 `json:"forgets"`
	// HoldUp is how long it goes on without its feed at its rating, in seconds.
	HoldUp float64           `json:"holdUp"`
	Tells  map[string]string `json:"tells"`
}

// Trip is a mean of the load over so many seconds above which a supply goes off.
type Trip struct {
	Load    float64 `json:"load"`
	Seconds float64 `json:"seconds"`
}

// Point is what is given of what is drawn at a part of the rating.
type Point struct {
	Load       float64 `json:"load"`
	Efficiency float64 `json:"efficiency"`
}

// Feed is where power comes from.
type Feed struct {
	Source
	// Name is that of its source, "" where the machine has none or several that no supply tells apart. That of a device alone is
	// the number of its cord.
	Name  string            `json:"name"`
	Share float64           `json:"share"`
	Tells map[string]string `json:"tells"`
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
