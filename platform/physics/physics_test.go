// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform/physics"
)

func near(got, want float64) bool { return math.Abs(got-want) <= 1e-9*math.Abs(want) }

func TestNode(t *testing.T) {
	d := device(t, node, where())
	if d.From != "published" || d.After != "https://example.com/sheet" ||
		!reflect.DeepEqual(d.Tells, map[string]string{"draw": "board.draw", "exhaust": "board.exhaust"}) {
		t.Errorf("the device is from %q, after %q, and tells %v", d.From, d.After, d.Tells)
	}

	// Parts go by name: board, gpu1, gpu2.
	want := physics.Part{Source: physics.Source{From: "published", Filled: []string{"clockExponent", "lowest", "share", "toAir"}},
		Name: "gpu1", Idle: 70, Busy: 700, Ready: 120, ClockExponent: 2, Leaks: 1.5, LeaksFrom: 60,
		Body: physics.Body{Stores: 900, Within: 0.02, Passes: 40}, Load: "gpu1.load", Cap: "gpu1.cap", Job: "gpu1.job",
		Foul:  "gpu1.foul",
		While: "host.power", Tells: map[string]string{"temperature": "gpu1.temp", "power": "gpu1.power"}}
	if len(d.Parts) != 3 || !reflect.DeepEqual(d.Parts[1], want) {
		t.Errorf("the parts are %+v", d.Parts)
	}
	if b := d.Parts[0]; b.Name != "board" || b.From != "invented" || b.Idle != 0 || b.Busy != 1 || b.Load != "board.watts" {
		t.Errorf("a part whose draw is told is %+v", b)
	}
	mover := physics.Mover{Source: physics.Source{From: "published"}, Name: "fan2", Still: 5, Turning: 150, Rotation: 12000,
		Speed: "board.duty", Tells: map[string]string{"rotation": "fan2.speed"}}
	if len(d.Movers) != 2 || !reflect.DeepEqual(d.Movers[1], mover) {
		t.Errorf("the movers are %+v", d.Movers)
	}

	if len(d.Supplies) != 2 || len(d.Feeds) != 2 {
		t.Fatalf("%d supplies and %d feeds", len(d.Supplies), len(d.Feeds))
	}
	if s := d.Supplies[0]; s.Feed != 0 || s.Rated != 2000 || s.Loss != [3]float64{0.01, 0.02, 0.03} || s.Efficiency != nil ||
		s.Body != (physics.Body{}) || !slices.Equal(s.Filled, []string{"stores"}) {
		t.Errorf("the first supply is %+v", s)
	}
	if s := d.Supplies[1]; s.Feed != 1 || len(s.Efficiency) != 3 ||
		s.Efficiency[1] != (physics.Point{Load: 0.5, Efficiency: 0.96}) ||
		s.Body != (physics.Body{Stores: 2000, ToAir: 3}) {
		t.Errorf("the second supply is %+v", s)
	}
	// Two thirds of the watts that can be given hang on the first feed.
	if f := d.Feeds[0]; f.Name != "feed-a" || !near(f.Share, 2./3) || !slices.Equal(f.Filled, []string{"share"}) {
		t.Errorf("the first feed is %+v", f)
	}
	if f := d.Feeds[1]; f.Name != "feed-b" || !near(f.Share, 1./3) || f.Tells["draw"] != "board.draw-b" {
		t.Errorf("the second feed is %+v", f)
	}

	a := d.Air
	if a.Inlet != "board.inlet" || a.Sensor != "board.sensor" || a.Flow != "board.flow" || a.Line != 0.6 ||
		!slices.Equal(a.Filled, []string{"intake", "line", "misreads"}) {
		t.Errorf("the air is %+v", a)
	}
	whole := physics.Passage{Full: 0.5, Stops: 175, Line: 0.6}
	if a.Face == nil || *a.Face != (physics.Face{Intake: whole, Total: whole}) {
		t.Errorf("a room is told %+v", a.Face)
	}
	s := a.Streams[0]
	if s.Name != "main" || s.Full != 0.5 || s.Exponent != 0.33 || s.Walls != 0.7 || s.Tells["outlet"] != "board.outlet" ||
		!slices.Equal(s.Filled, []string{"chassis", "exponent", "hole", "mixes"}) {
		t.Errorf("the stream is %+v", s)
	}
	stages := []physics.Stage{{Movers: []int{0, 1}},
		{Parts: []physics.Place{{Index: 1, Share: 0.5, Behind: []int{0}}, {Index: 2, Share: 0.5, Behind: []int{0, 1}}}},
		{Parts: []physics.Place{{Index: 0, Share: 1, Behind: []int{1}}}}}
	if !reflect.DeepEqual(s.Stages, stages) {
		t.Errorf("the stages are %+v", s.Stages)
	}
	if want := []string{": has invented numbers: parts/board"}; !slices.Equal(d.Notices, want) {
		t.Errorf("it says %q", d.Notices)
	}
}

func TestTray(t *testing.T) {
	// The layout has the GPUs in the way of the air too: what they give to it is their toAir.
	layout := where()
	layout.Liquid = []layoutfile.Stream{{Name: "left", Past: [][]string{{"gpu1"}}}, {Name: "right", Past: [][]string{{"gpu2"}}}}
	for name, text := range map[string]string{
		"stated": tray,
		"by the layout": strings.NewReplacer(`, past: ["fan{1..2}", board]`, "", ", past: [gpu1]", "", ", past: [gpu2]", "").
			Replace(tray),
	} {
		t.Run(name, func(t *testing.T) {
			d := device(t, text, layout)
			if len(d.Coolant) != 2 || len(d.Air.Streams) != 1 {
				t.Fatalf("%d circuits and %d streams of air", len(d.Coolant), len(d.Air.Streams))
			}
			c := d.Coolant[1]
			if c.Name != "right" || !near(c.Full, 5e-5) || c.Capacity != 4e6 || c.Exponent != 0 || c.Passes != 0 ||
				c.Inlet != "board.supply" || c.Flow != "board.flow" || c.Open != "board.valve" ||
				!reflect.DeepEqual(c.Stages, []physics.Stage{{Parts: []physics.Place{{Index: 2, Share: 1}}}}) {
				t.Errorf("a circuit is %+v", c)
			}
			if c := d.Coolant[0]; !near(c.Passes, 1e-4) || !slices.Contains(c.Filled, "exponent") {
				t.Errorf("the other is %+v", c)
			}
			if got := d.Air.Streams[0].Stages; !reflect.DeepEqual(got, []physics.Stage{{Movers: []int{0, 1}},
				{Parts: []physics.Place{{Index: 0, Share: 1}}}}) {
				t.Errorf("the air is past %+v", got)
			}
			if d.Air.Face != nil || !slices.Equal(d.Notices, []string{": every number is invented"}) {
				t.Errorf("a room is told %+v, and it says %q", d.Air.Face, d.Notices)
			}
		})
	}
}

func TestSmall(t *testing.T) {
	d := device(t, small, nil)
	if len(d.Parts) != 1 || d.Parts[0].Body != (physics.Body{Stores: 7000, ToAir: 50}) || d.Air.Streams != nil ||
		!reflect.DeepEqual(d.Feeds, []physics.Feed{{Source: physics.Source{From: "invented", Filled: []string{"share"}}, Share: 1,
			Tells: map[string]string{}}}) {
		t.Errorf("the smallest device is %+v", d)
	}
	m := machine(nil)
	m.Sources = []string{"feed-a"}
	if d, err := resolve(t, small, m); err != nil || d.Feeds[0].Name != "feed-a" {
		t.Errorf("one with a single feed: %+v, %v", d, err)
	}
}

// What is stated goes before what the layout or nobody says.
func TestStated(t *testing.T) {
	for _, c := range []struct {
		change
		holds func(d *physics.Device) bool
	}{
		{change{"the numbers with a default", "main: {full: 30,", "main: {full: 30, exponent: 0, mixes: 0.25,", ""},
			func(d *physics.Device) bool {
				s := d.Air.Streams[0]
				return s.Exponent == 0 && s.Stages[1].Mixes == 0.25 && slices.Equal(s.Filled, []string{"chassis", "hole"})
			}},
		{change{"lanes", "leaks: 1.5,", `leaks: 1.5, behind: ["fan{2..2}"],`, ""}, func(d *physics.Device) bool {
			return slices.Equal(d.Air.Streams[0].Stages[1].Parts[0].Behind, []int{1})
		}},
		{change{"shares", "leaks: 1.5,", "leaks: 1.5, share: 0.3,", ""}, func(d *physics.Device) bool {
			return d.Air.Streams[0].Stages[1].Parts[1].Share == 0.3 && !slices.Contains(d.Parts[1].Filled, "share")
		}},
		{change{"no walls, and so no lanes", "walls: 0.7, ", "", ""}, func(d *physics.Device) bool {
			return d.Air.Streams[0].Stages[1].Parts[0].Behind == nil
		}},
		{change{"what a room is told", "stops: 175",
			"line: 0.4\n  misreads: 0.1\n  intake: {full: 24, stops: 150}\n  stops: 175", ""},
			func(d *physics.Device) bool {
				return *d.Air.Face == physics.Face{Total: physics.Passage{Full: 0.5, Stops: 175, Line: 0.4},
					Intake: physics.Passage{Full: 0.4, Stops: 150, Line: 0.4}, Misreads: 0.1} && d.Air.Filled == nil
			}},
		{change{"the share of each feed", "feed-b: {", "feed-a: {share: 0.4}\n  feed-b: {share: 0.6, ", ""},
			func(d *physics.Device) bool { return d.Feeds[1].Share == 0.6 && d.Feeds[1].Filled == nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if d := device(t, c.in(t, node), where()); !c.holds(d) {
				t.Errorf("it comes to %+v", d)
			}
		})
	}
}

// A part is behind a mover that it shares more with than two that only touch, whose places are rounded, may seem to.
func TestTouching(t *testing.T) {
	for _, c := range []struct {
		name         string
		wide, raised float64 // the width of gpu1, and how high fan2 begins
		behind       []int
	}{
		{"as wide as the fan, but for a rounding", 120.005, 0, []int{0}},
		{"wider than that", 120.02, 0, []int{0, 1}},
		{"below the fan, but for a rounding", 200, 79.995, []int{0}},
		{"higher than that", 200, 79.98, []int{0, 1}},
	} {
		layout := where()
		layout.Parts[1].At[1], layout.Parts[2].Size[0] = c.raised, c.wide
		if got := device(t, node, layout).Air.Streams[0].Stages[1].Parts[0].Behind; !slices.Equal(got, c.behind) {
			t.Errorf("%s: it is behind %v, want %v", c.name, got, c.behind)
		}
	}
}

// The numbers at the very edge of what is allowed are.
func TestEdges(t *testing.T) {
	for _, c := range []change{
		{"ready as idle", "ready: 120", "ready: 70", ""},
		{"ready as busy, and so the least", "ready: 120", "ready: 700, lowest: 700", ""},
		{"dirt on what only passes heat on", "within: 0.02,", "", ""},
		{"the most air", "full: 30", "full: 6e7", ""},
		{"walls that are all", "walls: 0.7", "walls: 1", ""},
		{"a place that has all", "draw: watts,", "draw: watts, share: 1,", ""},
		{"shares that are all", "leaks: 1.5,", "leaks: 1.5, share: 0.5,", ""},
		{"nothing lost", "0.94], [0.5, 0.96], [1, 0.94]", "1], [0.5, 1], [10, 1]", ""},
		{"a loss that falls at first", "[0.01, 0.02, 0.03]", "[0.01, -0.02, 0.01]", ""},
		{"a loss that is all", "[0.01, 0.02, 0.03]", "[0, 1000, 0]", ""},
	} {
		t.Run(c.name, func(t *testing.T) { device(t, c.in(t, node), where()) })
	}
}

const (
	noSignal = "a name of no signal"
	noPart   = "no component of the hardware"
	leftOut  = "left out, and no other number can stand for it"
)

var nodeRefusals = []change{
	{"no word for where numbers come from", "from: published", "from: capture", "/from: " + layoutfile.NoFrom},
	{"another for a part", "from: invented", "from: guess", "/parts/board/from: " + layoutfile.NoFrom},
	{"what is no part", "  board: {", "  bored: {", "/parts/bored: " + noPart},
	{"a range that is none", "gpu{1..2}", "gpu{2..1}",
		"/parts/gpu{2..1}: has a range of something that is neither a number, unpadded, nor two in order, as 1..18"},
	{"a part twice", "  board: {", "  gpu2: {idle: 3}\n  board: {", "/parts/gpu{1..2}: gpu2 is there already"},
	{"a part that is a supply", "  psu1: {", "  board: {", "/supplies/board: board is there already"},
	{"busy below idle", "busy: 700", "busy: 60", "/parts/gpu{1..2}/busy: below idle"},
	{"busy that nothing reaches", "load: load, ", "",
		"/parts/gpu{1..2}/load: a load without busy, or busy without a load to reach it"},
	{"a job with one number", "ready: 120, ", "",
		"/parts/gpu{1..2}/job: a job without ready, or ready without a job that says when"},
	{"ready below idle", "ready: 120", "ready: 20", "/parts/gpu{1..2}/ready: not from idle to busy"},
	{"a cap that takes down to more than all", "ready: 120", "ready: 120, lowest: 701", "/parts/gpu{1..2}/lowest: above busy"},
	{"a clock that nobody measured so", "ready: 120", "ready: 120, clockExponent: 4",
		"/parts/gpu{1..2}/clockExponent: not from 1 to 3"},
	{"a draw beside others", "draw: watts", "draw: watts, idle: 3",
		"/parts/board/draw: beside idle, where a signal has all that the part draws"},
	{"less than nothing", "idle: 70", "idle: -1", "/parts/gpu{1..2}/idle: not from 0 to 1e+09"},
	{"no number", "idle: 70", "idle: .nan", "/parts/gpu{1..2}/idle: not from 0 to 1e+09"},
	{"without end", "busy: 700", "busy: .inf", "/parts/gpu{1..2}/busy: not from 0 to 1e+09"},
	{"leaks from nowhere", ", leaksFrom: 60", "", "/parts/gpu{1..2}/leaksFrom: " + leftOut},
	{"no leaks from somewhere", "leaks: 1.5, ", "", "/parts/gpu{1..2}/leaksFrom: with no leaks"},
	{"leaks that nothing holds", "leaks: 1.5", "leaks: 12",
		"/parts/gpu{1..2}/leaks: so much more as it warms that nothing holds it"},
	{"a body that stores nothing", "stores: 900, ", "", "/parts/gpu{1..2}/stores: " + leftOut},
	{"a part in a stream to which it passes nothing", "\n    passes: 40,", "",
		"/parts/gpu{1..2}/passes: left out, where gpu1 stands in a stream"},
	{"a signal that is none", "load: load", "load: lode", "/parts/gpu{1..2}/load: " + noSignal},
	{"a signal of something else", "cap: cap", "cap: board.cap", "/parts/gpu{1..2}/cap: " + noSignal},
	{"dirt of something else", "foul: foul", "foul: board.foul", "/parts/gpu{1..2}/foul: " + noSignal},
	{"dirt that nothing feels", "draw: watts, stores: 200, passes: 7", "draw: watts, stores: 200, toAir: 7, foul: board.valve",
		"/parts/board/foul: with neither within nor passes, which are what it makes worse"},
	{"a signal that cannot be read", "speed: board.duty", "speed: board.tiny",
		"/movers/fan{1..2}/speed: a count or a number in exponent form, which cannot be read here"},
	{"a region that is none", "while: host.power", "while: gpu1.power",
		"/parts/gpu{1..2}/while: a region that is the power of nothing the model holds"},
	{"a word that a part cannot tell", "{temperature: temp,", "{rotation: temp,",
		"/parts/gpu{1..2}/tells/rotation: none of temperature, inlet, power, clock"},
	{"two parts that tell one signal", "power: power}", "power: board.sum1}", "/parts/gpu{1..2}/tells/power: " + noSignal},
	{"an input that is told", "power: power}", "power: load}",
		"/parts/gpu{1..2}/tells/power: an input, which is told from outside of the machine"},
	{"a signal told that says how it moves", "power: power}", "power: cap}",
		"/parts/gpu{1..2}/tells/power: a signal whose from is no plain number, which is what it reads until it is told"},
	{"a signal told twice", "outlet: board.outlet", "outlet: board.draw",
		"/air/streams/main/tells/outlet: a signal that is told something already"},
	{"a rotation that no number gives", "rotation: 12000, ", "", "/movers/fan{1..2}/rotation: " + leftOut},
	{"a mover that draws what nobody says", "turning: 150, ", "", "/movers/fan{1..2}/turning: " + leftOut},
	{"no flow", "full: 30", "full: 0.04", "/air/streams/main/full: not from 0.05 to 6e+07"},
	{"all the air there is", "full: 30", "full: 1e8", "/air/streams/main/full: not from 0.05 to 6e+07"},
	{"walls of more than all", "walls: 0.7", "walls: 1.1", "/air/streams/main/walls: not from 0 to 1"},
	{"no inlet", "  inlet: board.inlet\n", "", "/air/inlet: left out, so that nothing says how warm the air comes"},
	{"a flow that nobody can tell", "flow: board.flow", "flow: board.valve",
		"/air/flow: a signal that is no input, so that nobody can tell it"},
	{"a passage with no pressure", "  stops: 175", "  misreads: 0.1",
		"/air/stops: left out, beside what is of no use without it"},
	{"a line that is too straight", "  stops: 175", "  line: 0.96", "/air/line: not from 0 to 0.95"},
	{"shares over the stream", "leaks: 1.5,", "leaks: 1.5, share: 0.6,",
		"/air/streams/main: a stage whose shares are more than the stream"},
	{"no share", "leaks: 1.5,", "leaks: 1.5, share: 0,", "/parts/gpu{1..2}/share: not above 0 and at most 1"},
	{"behind what does not move the air", "leaks: 1.5,", "leaks: 1.5, behind: [board],",
		"/parts/gpu{1..2}/behind/0: names what is no mover of the stream that gpu1 stands in"},
	{"behind one twice", "leaks: 1.5,", "leaks: 1.5, behind: [fan1, fan1],", "/parts/gpu{1..2}/behind/1: a name twice"},
	{"a body that only gives to the air", ", stores: 2000, toAir: 3", ", toAir: 3", "/supplies/psu2/stores: " + leftOut},
	{"a point at rest", "[0.2, 0.94]", "[0, 0.94]",
		"/supplies/psu2/efficiency/0/0: a load that is not above 0, above the one before and at most 10"},
	{"a load twice", "[0.5, 0.96]", "[0.2, 0.96]",
		"/supplies/psu2/efficiency/1/0: a load that is not above 0, above the one before and at most 10"},
	{"a load of too much", "[1, 0.94]", "[11, 0.94]",
		"/supplies/psu2/efficiency/2/0: a load that is not above 0, above the one before and at most 10"},
	{"nothing given", "[0.5, 0.96]", "[0.5, 0]",
		"/supplies/psu2/efficiency/1/1: an efficiency that is not above 0 and at most 1"},
	{"a feed that shares nothing", "feed-b: {", "feed-a: {share: 1}\n  feed-b: {share: 0, ",
		"/feeds/feed-b/share: not above 0 and at most 1"},
	{"a stream past a part that it is not past in the layout", "main: {full: 30,",
		`main: {full: 30, past: ["fan{1..2}", "gpu{1..2}", board, psu2],`,
		"/supplies/psu2/passes: left out, where psu2 stands in a stream"},
	{"no rating", "rated: 2000, ", "", "/supplies/psu1/rated: " + leftOut},
	{"no loss", ", loss: [0.01, 0.02, 0.03]", "", "/supplies/psu1/loss: has to be there, or efficiency, and not both"},
	{"a loss of two numbers", "[0.01, 0.02, 0.03]", "[0.01, 0.02]", "/supplies/psu1/loss: not a list of 3 numbers"},
	{"a loss at rest that gives", "[0.01, 0.02, 0.03]", "[-0.01, 0.02, 0.03]", "/supplies/psu1/loss/0: out of range"},
	{"a loss that gives at some load", "[0.01, 0.02, 0.03]", "[0.01, -0.05, 0.03]", "/supplies/psu1/loss: below 0 at some load"},
	{"two points", "[0.5, 0.96], ", "", "/supplies/psu2/efficiency: fewer than 3 points"},
	{"points out of order", "[0.5, 0.96]", "[0.1, 0.96]",
		"/supplies/psu2/efficiency/1/0: a load that is not above 0, above the one before and at most 10"},
	{"more than is drawn", "0.96", "1.01", "/supplies/psu2/efficiency/1/1: an efficiency that is not above 0 and at most 1"},
	{"a point of three numbers", "[0.5, 0.96]", "[0.5, 0.96, 1]", "/supplies/psu2/efficiency/1: not a load and an efficiency"},
	{"a supply on two feeds", "  psu1: {", "  psu3: {",
		"/supplies/psu3: psu3 hangs on 2 of the feeds of power, where it has to be 1"},
	{"a supply on none", "  psu1: {", "  nic: {", "/supplies/nic: nic hangs on 0 of the feeds of power, where it has to be 1"},
	{"a feed that is none", "  feed-b:", "  feed-c:", "/feeds/feed-c: no feed that the device draws from"},
	{"a share for one feed", "feed-b: {", "feed-b: {share: 0.5, ", "/feeds: some have a share and others none"},
	{"shares that are not all", "feed-b: {", "feed-a: {share: 0.5}\n  feed-b: {share: 0.4, ",
		"/feeds: shares that are not 1 together"},
	{"a stream past other things than in the layout", "main: {full: 30,", `main: {full: 30, past: ["fan{1..2}", "gpu{1..2}"],`,
		"/parts/board/passes: stated, and board stands in no stream"},
	{"a part of a stream of the layout in none here", "draw: watts, stores: 200, passes: 7", "draw: watts",
		"/parts/board/passes: left out, where board stands in a stream"},
	{"a stream of another name", "    main: {", "    side: {",
		"/air/streams/side/past: left out, and layout.yaml has no stream of that name past something that the block knows"},
	{"a stream of another name past the same", "    main: {", `    side: {past: ["fan{1..2}", "gpu{1..2}", board], `,
		"/parts/board: board is in the air side here, and in the air main in layout.yaml"},
	{"a mover in no stream here", "main: {full: 30,", `main: {full: 30, past: [fan1, "gpu{1..2}", board],`,
		"/movers/fan{1..2}: fan2 is in no stream here, and in the air main in layout.yaml"},
	{"more names than are allowed", "gpu{1..2}", "gpu{1..5000}", "/parts/gpu{1..5000}: stands for more than are allowed"},
}

var trayRefusals = []change{
	{"a coolant that takes up nothing", "4.0e6, passes: 6", "0.5, passes: 6", "/coolant/left/capacity: not from 1 to 1e+09"},
	{"too little of it", "left: {full: 3", "left: {full: 1e-6", "/coolant/left/full: too little to take up 1 W/K"},
	{"a circuit that is as warm as nobody says", "passes: 6, inlet: board.supply,", "passes: 6,",
		"/coolant/left/inlet: left out, so that nothing says how warm the coolant comes"},
	{"a circuit that nothing moves", "flow: board.flow, past: [gpu1]", "past: [gpu1]",
		"/coolant/left/flow: left out of a circuit with no mover, so that nothing ever passes"},
	{"air that nothing moves", `["fan{1..2}", board]`, "[board]",
		"/air/flow: left out where no stream has a mover, so that nothing ever passes"},
	{"a part in two streams", "[gpu2]", "[gpu2, gpu1]", "/coolant/right/past/1: gpu1 is in a stream already"},
	{"a stream past what has no numbers", "[gpu2]", "[gpu2, nic]",
		"/coolant/right/past/1: names what is no part, supply or mover of the block"},
	{"a part in the air and in a coolant", "past: [gpu2]", "past: [board]",
		"/air/streams/main/past/1: board is in a stream already"},
	{"some with a share", "[gpu2]}",
		"[[gpu2, psu1]]}\nsupplies: {psu1: {rated: 1, loss: [0, 0, 0], stores: 1, passes: 1, share: 0.5}}",
		"/coolant/right/past/0: a stage where some have a share and others none"},
	{"no air", "air: {inlet: board.inlet, streams: {main: {full: 6, past: [\"fan{1..2}\", board]}}}\n", "",
		"/air: left out, so that nothing says how warm the air is"},
}

func TestRefuses(t *testing.T) {
	refused := func(t *testing.T, text string, layout *layoutfile.Machine, says string) {
		t.Helper()
		d, err := resolve(t, text, machine(layout))
		reference := strings.HasSuffix(says, noSignal) || strings.HasSuffix(says, noPart) || strings.Contains(says, "no feed") ||
			strings.Contains(says, "a region")
		kind := physics.ErrInvalid
		if reference {
			kind = physics.ErrReference
		}
		if d != nil || !errors.Is(err, kind) || err.Error() != kind.Error()+": "+says {
			t.Errorf("refused as %v, want %q", err, says)
		}
	}
	for _, c := range nodeRefusals {
		t.Run(c.name, func(t *testing.T) { refused(t, c.in(t, node), where(), c.says) })
	}
	for _, c := range trayRefusals {
		t.Run(c.name, func(t *testing.T) { refused(t, c.in(t, tray), nil, c.says) })
	}
}

// What the layout does not know it does not speak against.
func TestLayoutSilent(t *testing.T) {
	for name, edit := range map[string]func(m *layoutfile.Machine){
		"no coolant": func(m *layoutfile.Machine) { m.Liquid = nil },
		"no air": func(m *layoutfile.Machine) {
			m.Air = nil
			m.Liquid = []layoutfile.Stream{{Name: "left", Past: [][]string{{"gpu1"}}},
				{Name: "right", Past: [][]string{{"gpu2"}}}}
		},
		"no movers": func(m *layoutfile.Machine) { m.Air[0].Movers = nil },
		"a loop within": func(m *layoutfile.Machine) {
			m.Liquid = nil
			m.Air = append(m.Air, layoutfile.Stream{Name: "inner", Past: [][]string{{"psu1"}}, CooledBy: "nic"})
		},
	} {
		layout := where()
		edit(layout)
		if d := device(t, tray, layout); len(d.Notices) != 1 {
			t.Errorf("%s: it says %q", name, d.Notices)
		}
	}
	layout := where()
	layout.Air[0].Past = append(layout.Air[0].Past, []string{"nic", "psu3"})
	d := device(t, node, layout)
	if want := ": has no numbers for what the streams of layout.yaml pass: nic, psu3"; !slices.Contains(d.Notices, want) ||
		len(d.Air.Streams[0].Stages) != 3 {
		t.Errorf("a layout that passes more says %q", d.Notices)
	}
}

func TestManySilent(t *testing.T) {
	layout := where()
	layout.Air[0].Past = append(layout.Air[0].Past, strings.Fields("c1 c2 c3 c4 c5 c6 c7 c8 c9"))
	want := ": has no numbers for what the streams of layout.yaml pass: c1, c2, c3, c4, c5, c6, c7, c8 and 1 more"
	if d := device(t, node, layout); !slices.Contains(d.Notices, want) {
		t.Errorf("it says %q", d.Notices)
	}
}

// A layout that lists what a stream passes speaks against more of it.
func TestLayoutHolds(t *testing.T) {
	more := strings.NewReplacer("main: {full: 30,", `main: {full: 30, past: ["fan{1..2}", "gpu{1..2}", board, psu2],`,
		"stores: 2000, toAir: 3", "stores: 2000, passes: 3").Replace(node)
	layout := where()
	_, err := resolve(t, more, machine(layout))
	want := "is not valid physics: /supplies/psu2: psu2 is in the air main here, and in no stream in layout.yaml"
	if err == nil || err.Error() != want {
		t.Errorf("a supply that the layout has in no stream: %v", err)
	}
	layout.Air[0].Movers = []string{"fan1"}
	if _, err := resolve(t, tray, machine(layout)); err == nil || !strings.HasSuffix(err.Error(),
		"/movers/fan{1..2}: fan2 is in the air main here, and in no stream in layout.yaml") {
		t.Errorf("a fan that the layout has in no stream: %v", err)
	}
}

// A kind that the file states and that is another is told of, and one that it does not state is not.
func TestKinds(t *testing.T) {
	text := strings.NewReplacer("cap: cap", "cap: board.inlet", "flow: board.flow", "sensor: board.pull",
		"sensor: board.sensor", "flow: board.flow", "draw: board.draw-b", "draw: fan1.speed",
		", tells: {rotation: speed}", "", "rotation: 12000, ", "").Replace(node)
	d := device(t, text, where())
	want := []string{"/feeds/feed-b/tells/draw: takes the signal as of the kind power, and it is rotation",
		"/parts/gpu{1..2}/cap: takes the signal as of the kind power, and it is temperature",
		": has invented numbers: parts/board"}
	want = append(want, "/air/sensor: takes the signal as of the kind temperature, and it is power")
	slices.Sort(d.Notices)
	slices.Sort(want)
	if !slices.Equal(d.Notices, want) {
		t.Errorf("it says %q", d.Notices)
	}
}

func TestNoPart(t *testing.T) {
	_, err := resolve(t, "{from: invented, air: {inlet: board.inlet}, parts: {}}", machine(nil))
	if err == nil || err.Error() != "is not valid physics: /parts: no part, and so nothing that draws power" {
		t.Errorf("a device of nothing: %v", err)
	}
}
