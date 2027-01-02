// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"maps"
	"slices"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/fault"
)

// Block is the block as a hardware file says it. A key of a mapping of parts, movers or supplies may have a range. A number left
// out is nil, which is not to say 0.
type Block struct {
	From     string                 `yaml:"from"`
	After    string                 `yaml:"after,omitempty"`
	Air      *airForm               `yaml:"air,omitempty"`
	Coolant  map[string]coolantForm `yaml:"coolant,omitempty"`
	Parts    map[string]partForm    `yaml:"parts"`
	Movers   map[string]moverForm   `yaml:"movers,omitempty"`
	Supplies map[string]supplyForm  `yaml:"supplies,omitempty"`
	Feeds    map[string]feedForm    `yaml:"feeds,omitempty"`
	Tells    map[string]string      `yaml:"tells,omitempty"`
}

type airForm struct {
	Inlet    string      `yaml:"inlet"`
	Sensor   string      `yaml:"sensor,omitempty"`
	Flow     string      `yaml:"flow,omitempty"`
	Line     *float64    `yaml:"line,omitempty"`
	Stops    *float64    `yaml:"stops,omitempty"`
	Intake   *intakeForm `yaml:"intake,omitempty"`
	Misreads *float64    `yaml:"misreads,omitempty"`
	// InletLimit is of a device alone, or of a machine that names no signal: any other hardware file has its limits in limits.
	InletLimit *float64              `yaml:"inletLimit,omitempty"`
	Streams    map[string]streamForm `yaml:"streams,omitempty"`
}

type intakeForm struct {
	Full  *float64 `yaml:"full"`
	Stops *float64 `yaml:"stops"`
}

type streamForm struct {
	From     string             `yaml:"from,omitempty"`
	Full     *float64           `yaml:"full"`
	Exponent *float64           `yaml:"exponent,omitempty"`
	Walls    *float64           `yaml:"walls,omitempty"`
	Chassis  *float64           `yaml:"chassis,omitempty"`
	Hole     *float64           `yaml:"hole,omitempty"`
	Mixes    *float64           `yaml:"mixes,omitempty"`
	Past     []layoutfile.Stage `yaml:"past,omitempty"`
	Tells    map[string]string  `yaml:"tells,omitempty"`
}

type coolantForm struct {
	Stream   streamForm `yaml:",inline"`
	Capacity *float64   `yaml:"capacity"`
	Passes   *float64   `yaml:"passes,omitempty"`
	Inlet    string     `yaml:"inlet"`
	Flow     string     `yaml:"flow,omitempty"`
	Open     string     `yaml:"open,omitempty"`
}

type bodyForm struct {
	Stores *float64 `yaml:"stores,omitempty"`
	Within *float64 `yaml:"within,omitempty"`
	Passes *float64 `yaml:"passes,omitempty"`
	ToAir  *float64 `yaml:"toAir,omitempty"`
	Share  *float64 `yaml:"share,omitempty"`
	Behind []string `yaml:"behind,omitempty"`
}

type partForm struct {
	From          string            `yaml:"from,omitempty"`
	Idle          *float64          `yaml:"idle,omitempty"`
	Busy          *float64          `yaml:"busy,omitempty"`
	Ready         *float64          `yaml:"ready,omitempty"`
	ClockExponent *float64          `yaml:"clockExponent,omitempty"`
	Leaks         *float64          `yaml:"leaks,omitempty"`
	LeaksFrom     *float64          `yaml:"leaksFrom,omitempty"`
	Lowest        *float64          `yaml:"lowest,omitempty"`
	Load          string            `yaml:"load,omitempty"`
	Draw          string            `yaml:"draw,omitempty"`
	Cap           string            `yaml:"cap,omitempty"`
	Job           string            `yaml:"job,omitempty"`
	Foul          string            `yaml:"foul,omitempty"`
	Die           *float64          `yaml:"die,omitempty"`
	Limit         *float64          `yaml:"limit,omitempty"` // as InletLimit
	While         string            `yaml:"while,omitempty"`
	Body          bodyForm          `yaml:",inline"`
	Tells         map[string]string `yaml:"tells,omitempty"`
}

type moverForm struct {
	From     string            `yaml:"from,omitempty"`
	Still    *float64          `yaml:"still,omitempty"`
	Turning  *float64          `yaml:"turning"`
	Rotation *float64          `yaml:"rotation,omitempty"`
	Speed    string            `yaml:"speed,omitempty"`
	Curve    *curveForm        `yaml:"curve,omitempty"`
	While    string            `yaml:"while,omitempty"`
	In       string            `yaml:"in,omitempty"`
	Tells    map[string]string `yaml:"tells,omitempty"`
}

type supplyForm struct {
	From       string            `yaml:"from,omitempty"`
	Rated      *float64          `yaml:"rated"`
	Loss       []float64         `yaml:"loss,omitempty"`
	Efficiency [][]float64       `yaml:"efficiency,omitempty"`
	Cord       *int              `yaml:"cord,omitempty"` // of a device alone
	Limits     [][]float64       `yaml:"limits,omitempty"`
	Retries    *int32            `yaml:"retries,omitempty"`
	RetryAfter *float64          `yaml:"retryAfter,omitempty"`
	Forgets    *float64          `yaml:"forgets,omitempty"`
	HoldUp     *float64          `yaml:"holdUp,omitempty"`
	Body       bodyForm          `yaml:",inline"`
	Tells      map[string]string `yaml:"tells,omitempty"`
}

type feedForm struct {
	Share *float64          `yaml:"share,omitempty"`
	Tells map[string]string `yaml:"tells,omitempty"`
}

// signal is the place of the first signal that the block names, "" for one that names none.
func (b *Block) signal() string {
	at := ""
	found := func(place, signal string) {
		if at == "" && signal != "" {
			at = place
		}
	}
	told := func(place string, tells map[string]string) {
		for _, word := range slices.Sorted(maps.Keys(tells)) {
			found(place+"/tells/"+fault.Key(word), tells[word])
		}
	}
	told("", b.Tells)
	if a := b.Air; a != nil {
		found("/air/inlet", a.Inlet)
		found("/air/sensor", a.Sensor)
		found("/air/flow", a.Flow)
		for _, name := range slices.Sorted(maps.Keys(a.Streams)) {
			told("/air/streams/"+fault.Key(name), a.Streams[name].Tells)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.Coolant)) {
		c, place := b.Coolant[name], "/coolant/"+fault.Key(name)
		found(place+"/inlet", c.Inlet)
		found(place+"/flow", c.Flow)
		found(place+"/open", c.Open)
		told(place, c.Stream.Tells)
	}
	for _, name := range slices.Sorted(maps.Keys(b.Parts)) {
		p, place := b.Parts[name], "/parts/"+fault.Key(name)
		found(place+"/load", p.Load)
		found(place+"/draw", p.Draw)
		found(place+"/cap", p.Cap)
		found(place+"/job", p.Job)
		found(place+"/foul", p.Foul)
		told(place, p.Tells)
	}
	for _, name := range slices.Sorted(maps.Keys(b.Movers)) {
		m, place := b.Movers[name], "/movers/"+fault.Key(name)
		found(place+"/speed", m.Speed)
		told(place, m.Tells)
	}
	for _, name := range slices.Sorted(maps.Keys(b.Supplies)) {
		told("/supplies/"+fault.Key(name), b.Supplies[name].Tells)
	}
	for _, name := range slices.Sorted(maps.Keys(b.Feeds)) {
		told("/feeds/"+fault.Key(name), b.Feeds[name].Tells)
	}
	return at
}
