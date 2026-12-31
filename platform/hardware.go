// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// Hardware is the machine: what it is made of, how its controllers are wired to it, and its statechart.
type Hardware struct {
	Header        `yaml:",inline"`
	SKU           string                  `yaml:"sku"`
	Computers     map[string]Computer     `yaml:"computers"`
	Components    map[string]Component    `yaml:"components"`
	Power         Power                   `yaml:"power"`
	Signals       map[string]Signal       `yaml:"signals"`
	Counters      map[string]CounterRow   `yaml:"counters"`
	Links         map[string]Link         `yaml:"links"`
	Faults        Faults                  `yaml:"faults"`
	Wiring        map[string]Wiring       `yaml:"wiring"`
	FirmwareRules map[string]FirmwareRule `yaml:"firmwareRules"`
	Statechart    map[string]Chart        `yaml:"statechart"`
	Hosts         map[string]Host         `yaml:"hosts"`
	Enclosure     *Enclosure              `yaml:"enclosure,omitempty"`
	Limits        map[string]LimitRule    `yaml:"limits,omitempty"`
	Thresholds    *Thresholds             `yaml:"thresholds,omitempty"`
	Alarms        map[string]Alarm        `yaml:"alarms,omitempty"`
	Physics       *physics.Block          `yaml:"physics,omitempty"`
}

// Host is how the host of one computer, keyed by its id, boots and stops: its POST states, each held for its time, the
// state that completes the boot, the state a POST that finds nothing to boot ends at instead, how long its OS takes to
// honour a graceful request, how long the computer takes to power on or off, the part that holds its settings, and which
// of its serial ports its console is on, the one wired to the controller. A field not given takes the node's default; a
// host with no no-boot state cannot be left with nothing to boot. StartsWhile is the condition, a guard's, under which
// the computer runs as it is powered on or reset: while it does not hold, it has power and starts nothing. ResetWhenOff
// is ResetStarts where a host reset or a DC cycle of the computer turns it on when it is off, but for a power cycle over
// IPMI, which is refused then. Install is what an image that installs the computer does, whatever StartsWhile says, and
// nothing where none can.
type Host struct {
	Post         []PostStep     `yaml:"post"`
	Complete     string         `yaml:"complete"`
	NoBoot       string         `yaml:"noBoot"`
	ConsolePort  string         `yaml:"consolePort"`
	Settings     *HostSettings  `yaml:"settings"`
	ShutdownTime *time.Duration `yaml:"shutdownTime"`
	PowerTime    *time.Duration `yaml:"powerTime"`
	StartsWhile  string         `yaml:"startsWhile,omitempty"`
	ResetWhenOff string         `yaml:"resetWhenOff,omitempty"`
	Install      *HostInstall   `yaml:"install,omitempty"`
}

// ResetStarts is a computer that a reset turns on when it is off, which it otherwise leaves so.
const ResetStarts = "start"

// HostSettings names the firmware of a part that holds a host's settings: a change of the image active in it empties
// the settings staged for the host, unless Kept says they outlive it.
type HostSettings struct {
	Part     string `yaml:"part"`
	Firmware string `yaml:"firmware"`
	Kept     bool   `yaml:"kept"`
}

// PostStep is one state of a POST and how long it is held.
type PostStep struct {
	State string        `yaml:"state"`
	For   time.Duration `yaml:"for"`
}

// Computer is one computer of the node, keyed by its id. It has no keys of its own.
type Computer struct{}

// Component is one part. Class sets a part apart from others of its kind that carry their own firmware line.
// Board is the part that carries it, whose seating its own follows. Firmware lists its firmware kinds, and Choices its
// choices, by name.
type Component struct {
	Kind     string            `yaml:"kind"`
	Class    string            `yaml:"class"`
	Board    string            `yaml:"board"`
	Firmware []string          `yaml:"firmware"`
	Choices  map[string]Choice `yaml:"choices,omitempty"`
}

// Power is the power graph: the feeds, which parts each feeds, and the constraints on requests to the hardware,
// by id.
type Power struct {
	Sources     map[string]PowerSource `yaml:"sources"`
	Graph       map[string][]string    `yaml:"graph"`
	Constraints map[string]Constraint  `yaml:"constraints"`
}

// PowerSource is one feed; External marks a port the node does not control. One that is not and has the name of a component
// feeds while that component is fed.
type PowerSource struct {
	External bool `yaml:"external"`
}

// Constraint gates a request: when When holds, Require must hold for the request named by For.
type Constraint struct {
	When    string `yaml:"when"`
	Require string `yaml:"require"`
	For     string `yaml:"for"`
}

// Signal is one node of the signal graph. One that is an Input takes its value from outside the machine, and reads From, a
// plain number, until it is given one. Kind is what it is, "" where the file does not say.
type Signal struct {
	From  string     `yaml:"from"`
	Input bool       `yaml:"input,omitempty"`
	Kind  SignalKind `yaml:"kind,omitempty"`
}

// CounterRow is one row of the counter reset table: the counters it holds, by signal pattern; where they live, the
// machine or a controller by its id; and the events that reset them as they reach a counter's part, each as the part's
// chart takes it, or ac-loss or reseat, which reach a part whatever its chart. A counter living in a controller also
// resets when that controller boots. A counter no row holds never resets.
type CounterRow struct {
	Signals []string `yaml:"signals"`
	Lives   string   `yaml:"lives"`
	ResetOn []string `yaml:"resetOn,omitempty"`
}

// InMachine is where a counter lives that no controller's boot resets.
const InMachine = "machine"

// Link is the link one part, keyed by its id, trains on its bus: the width, in lanes, it trains at seated well, and the
// most it trains at while it or a part carrying it sits badly, half its width rounded down where not given.
type Link struct {
	Width     int  `yaml:"width"`
	Misseated *int `yaml:"misseated,omitempty"`
}

// maxLinkWidth is the widest link a part may state.
const maxLinkWidth = 64

// Faults says how the machine's faults end. PoweredReseat is what a reseat of a part with power leaves: ReseatClears, the
// default, as a reseat without power does; ReseatMisseats, the part badly seated afresh; or ReseatUnchanged. A condition
// on a part ends at each event of ConditionClearedOn as it reaches the part, beside the operator's clear and a replace;
// the health a resource keeps after its condition ends falls back to the part's at each event of KeptClearedOn, beside
// a replace. Each event is one Events names. A part that is out has no readings, but for the signals that a pattern of
// KeptReadings fits: they keep what they last read, as does what goes by them, until the part is back or the AC is lost.
type Faults struct {
	PoweredReseat      string   `yaml:"poweredReseat,omitempty"`
	ConditionClearedOn []string `yaml:"conditionClearedOn,omitempty"`
	KeptClearedOn      []string `yaml:"keptClearedOn,omitempty"`
	KeptReadings       []string `yaml:"keptReadings,omitempty"`
}

// The outcomes of a reseat of a part with power.
const (
	ReseatClears    = "clear"
	ReseatMisseats  = "misseat"
	ReseatUnchanged = "unchanged"
)

// Events are the events a part goes through: those a statechart takes from its parent, a guard gates, and a counter
// resets on.
var Events = []string{"ac-loss", "ac-restore", "standby", "power-on", "power-off", "perst", "host-reset", "dc-cycle",
	"ac-cycle", "controller-reset", "reseat"}

// Propagate is what a chart does with an event of its parent that it goes through itself.
const Propagate = "propagate"

// Requests are the events that a constraint may gate, each one that a computer is asked for.
var Requests = []string{"power-on", "power-off", "host-reset", "dc-cycle", "ac-cycle"}

// Wiring is what one controller can reach: sensors, power, and the flashes it writes, whose slots it reports; and
// how long it boots after its reset or the return of AC, the node's default where not given.
type Wiring struct {
	Sensors []string       `yaml:"sensors"`
	Power   string         `yaml:"power"`
	Flash   []string       `yaml:"flash"`
	Boot    *time.Duration `yaml:"boot"`
}

// Chart is the statechart of one computer or component: its regions, its guards, and what it does with each
// parent event: "propagate" it, or transform it into the event named. A parent event it does not list, it
// ignores. Parent is the node when empty.
type Chart struct {
	Parent       string            `yaml:"parent"`
	Regions      []string          `yaml:"regions"`
	ParentEvents map[string]string `yaml:"parentEvents"`
	Guards       map[string]string `yaml:"guards"`
}

// The serial ports a host's console may be on: its first and its second.
const (
	FirstPort  = "ttyS0"
	SecondPort = "ttyS1"
)

const hardwareFile = "hardware.yaml"

// checkParts refuses a part that a FRU device of i is on, or whose presence a sensor of i reads, and that the hardware does
// not have.
func (h *Hardware) checkParts(i *IPMI) error {
	if i == nil {
		return nil
	}
	const why = ": a part that the hardware does not have"
	for n, f := range i.FRU {
		if f.Part != "" && !h.has(f.Part) {
			return fmt.Errorf("/ipmi/fru/%d/part%s", n, why)
		}
	}
	for n, r := range i.SDR {
		if r.Reading == nil {
			continue
		}
		if part, shown := strings.CutPrefix(r.Reading.Source, partPrefix); shown && !h.has(part) {
			return fmt.Errorf("/ipmi/sdr/%d/reading/source%s", n, why)
		}
	}
	return nil
}

func (h *Hardware) has(component string) bool {
	_, ok := h.Components[component]
	return ok
}

// malformed and reference refuse the hardware file at a place of it.
func malformed(at, why string) error { return refusal(hardwareFile, ErrMalformed, at+": "+why) }
func reference(at, why string) error { return refusal(hardwareFile, ErrReference, at+": "+why) }

// checkControllers requires the wiring to name each controller of the topology, since a controller's reset is of its own
// wiring, and no other.
func (h *Hardware) checkControllers(t *Topology) error {
	for _, c := range slices.Sorted(maps.Keys(t.Controllers)) {
		if _, ok := h.Wiring[c]; !ok {
			return reference("/wiring", "a controller the wiring does not name, "+c)
		}
	}
	for _, c := range slices.Sorted(maps.Keys(h.Wiring)) {
		if _, ok := t.Controllers[c]; !ok {
			return reference("/wiring/"+fault.Key(c), "wiring for a controller the topology does not list")
		}
	}
	return nil
}

// checkVersions requires each version of the bundle in file to be of some component's firmware.
func (h *Hardware) checkVersions(file string, b *Bundle) error {
	for _, k := range slices.Sorted(maps.Keys(b.Components)) {
		if !firmwareOf(h, k) {
			return refusal(file, ErrReference, "/components/"+fault.Key(k)+": a version for no component's firmware")
		}
	}
	return nil
}

// Rules parses the expressions of h. It refuses, at the place, an h that no machine can run whatever state it starts in.
func (h *Hardware) Rules() (*Rules, error) {
	if err := h.check(); err != nil {
		return nil, err
	}
	r := &Rules{Constraints: map[string]Requirement{}, Guards: map[string]map[string]Guard{}, Starts: map[string]Guard{}}
	var err error
	if r.Signals, err = h.graph(); err != nil {
		return nil, err
	}
	if err := cmp.Or(h.checkLimits(r.Signals), h.checkAlarms(), h.requirements(r), h.guards(r), h.runs(r),
		checkCounters(h, r.Signals), refusedBy(hardwareFile, fault.Under(h.checkKeptReadings(), "faults")),
		h.checkEnclosure(r.Signals)); err != nil {
		return nil, err
	}
	if err := h.checkEvents(r.Signals); err != nil {
		return nil, err
	}
	return r, nil
}

// check holds what h says of its parts, its power, its wiring, its hosts and its statechart to its own names and to bounds.
func (h *Hardware) check() error {
	if err := checkNames(h); err != nil {
		return refusedBy(hardwareFile, err)
	}
	for _, k := range slices.Sorted(maps.Keys(h.FirmwareRules)) {
		if err := h.FirmwareRules[k].check(); err != nil {
			return refusedBy(hardwareFile, fault.Under(err, "firmwareRules/"+fault.Key(k)))
		}
	}
	for _, c := range slices.Sorted(maps.Keys(h.Components)) {
		comp, at := h.Components[c], "/components/"+c
		for i, fw := range comp.Firmware {
			at := at + "/firmware/" + strconv.Itoa(i)
			if _, ok := h.FirmwareRule(c, fw); !ok {
				return reference(at, "firmware with no realising reset, a rule of firmwareRules")
			}
			if slices.Contains(statekey.ClassWords, fw) {
				return malformed(at, "a firmware kind that is a word of the machine's own keys")
			}
		}
		if err := comp.checkChoices(); err != nil {
			return refusedBy(hardwareFile, fault.Below(err, at))
		}
		if _, ok := h.Components[comp.Board]; comp.Board != "" && !ok {
			return reference(at+"/board", "a board that is not a component")
		}
		for b, n := comp.Board, 0; b != ""; b, n = h.Components[b].Board, n+1 {
			if b == c || n > len(h.Components) {
				return malformed(at+"/board", "a part carried, at any depth, by itself")
			}
		}
	}
	for _, c := range slices.Sorted(maps.Keys(h.Links)) {
		at := "/links/" + fault.Key(c)
		if _, ok := h.Components[c]; !ok {
			return reference(at, "a link of a part that is not a component")
		}
		if w := h.Links[c].Width; w < 1 || w > maxLinkWidth {
			return malformed(at+"/width", "a link width that is not a whole number of lanes the bus carries, 1 to 64")
		}
		if bad := h.Links[c].Misseated; bad != nil && (*bad < 0 || *bad >= h.Links[c].Width) {
			return malformed(at+"/misseated", "a width seated badly that is not below the width seated well")
		}
	}
	if err := cmp.Or(refusedBy(hardwareFile, fault.Under(checkFaults(h.Faults), "faults")), checkWiring(h),
		checkHosts(h)); err != nil {
		return err
	}
	for _, src := range slices.Sorted(maps.Keys(h.Power.Graph)) {
		at := "/power/graph/" + fault.Key(src)
		if _, ok := h.Power.Sources[src]; !ok {
			return reference(at, "a power graph from a source it does not declare")
		}
		for i, c := range h.Power.Graph[src] {
			if _, ok := h.Components[c]; !ok {
				return reference(at+"/"+strconv.Itoa(i), "a power graph to a part that is not a component")
			}
		}
		if h.feedsItself(src) {
			return malformed(at, "a part fed, at any depth, by itself")
		}
	}
	return checkCharts(h)
}

// feedsItself says whether the power graph leads from source back to it.
func (h *Hardware) feedsItself(source string) bool { return h.reaches(source, source) }

// reaches says whether the power graph leads from source to what is fed.
func (h *Hardware) reaches(source, fed string) bool {
	seen := map[string]bool{}
	for next := []string{source}; len(next) > 0; next = next[1:] {
		for _, part := range h.Power.Graph[next[0]] {
			if part == fed {
				return true
			}
			if !seen[part] {
				seen[part] = true
				next = append(next, part)
			}
		}
	}
	return false
}

// checkNames requires every name machine keys are built from to be a plain name, and none to be the node's.
func checkNames(h *Hardware) error {
	plain := func(id string) error { return refuse(!IsName(id), "", "a name that is not a plain name") }
	return cmp.Or(
		fault.Values("computers", h.Computers, func(id string, _ Computer) error {
			_, both := h.Components[id]
			return cmp.Or(plain(id), refuse(id == "node", "", "a part named for the node"),
				refuse(both, "", "a computer and a component with one id"))
		}),
		fault.Values("components", h.Components, func(id string, c Component) error {
			return cmp.Or(plain(id), refuse(id == "node", "", "a part named for the node"), fault.Under(plain(c.Kind), "kind"),
				refuse(c.Class != "" && !IsName(c.Class), "/class", "a name that is not a plain name"),
				fault.Each("firmware", c.Firmware, plain))
		}),
		fault.Values("power/constraints", h.Power.Constraints, func(id string, c Constraint) error {
			return cmp.Or(plain(id), word("/for", c.For, Requests))
		}))
}

// checkWiring requires each pattern to be one and to match a component, power to be wired to a computer, and each flash to be
// written by at most one controller, which reports its slots.
func checkWiring(h *Hardware) error {
	comps := slices.Sorted(maps.Keys(h.Components))
	matching := func(at, pattern string) ([]string, error) {
		if _, err := path.Match(pattern, ""); err != nil || strings.ContainsAny(pattern, "/.") {
			return nil, refusal(hardwareFile, ErrMalformed, at+": a wiring pattern that is not one")
		}
		m := slices.DeleteFunc(slices.Clone(comps), func(c string) bool { ok, _ := path.Match(pattern, c); return !ok })
		if len(m) == 0 {
			return nil, refusal(hardwareFile, ErrReference, at+": a wiring pattern that matches no component")
		}
		return m, nil
	}
	flashedBy := map[string]string{}
	for _, ctl := range slices.Sorted(maps.Keys(h.Wiring)) {
		w, at := h.Wiring[ctl], "/wiring/"+fault.Key(ctl)
		if _, ok := h.Computers[w.Power]; w.Power != "" && !ok {
			return refusal(hardwareFile, ErrReference, at+"/power: power wired to something that is not a computer")
		}
		for i, s := range w.Sensors {
			at := at + "/sensors/" + strconv.Itoa(i)
			comp, sig, _ := strings.Cut(s, ".")
			if _, err := path.Match(sig, ""); err != nil {
				return refusal(hardwareFile, ErrMalformed, at+": a wiring pattern that is not one")
			}
			if _, err := matching(at, comp); err != nil {
				return err
			}
		}
		for i, f := range w.Flash {
			at := at + "/flash/" + strconv.Itoa(i)
			m, err := matching(at, f)
			if err != nil {
				return err
			}
			for _, c := range m {
				if other, ok := flashedBy[c]; ok && other != ctl {
					return refusal(hardwareFile, ErrMalformed, at+": a flash two controllers write")
				}
				flashedBy[c] = ctl
			}
		}
	}
	return nil
}

// checkCounters requires each row of the counter table to hold counters by patterns that are ones and each match
// one, matching no signal that is not a counter, no signal held by two rows, to live in the machine or a controller that
// the wiring names, and to name each event once, an event a part goes through.
func checkCounters(h *Hardware, g *signal.Graph) error {
	held := map[string]bool{}
	for _, k := range slices.Sorted(maps.Keys(h.Counters)) {
		r, at := h.Counters[k], "/counters/"+fault.Key(k)
		_, ctl := h.Wiring[r.Lives]
		switch {
		case !ctl && r.Lives != InMachine:
			return refusal(hardwareFile, ErrReference, at+"/lives: a counter living neither in the machine nor in a controller")
		case ctl && r.Lives == InMachine:
			return refusal(hardwareFile, ErrMalformed, at+"/lives: a counter living in the machine, which a controller is named")
		}
		seen := map[string]bool{}
		for i, ev := range r.ResetOn {
			if !slices.Contains(Events, ev) || seen[ev] {
				return refusal(hardwareFile, ErrMalformed,
					at+"/resetOn/"+strconv.Itoa(i)+": a reset event no part goes through, or one named twice")
			}
			seen[ev] = true
		}
		if len(r.Signals) == 0 {
			return refusal(hardwareFile, ErrMalformed, at+"/signals: a counter row holding no signals")
		}
		mine := map[string]bool{} // what this row holds; one pattern of it may overlap another
		for i, p := range r.Signals {
			if _, err := path.Match(p, ""); err != nil {
				return refusal(hardwareFile, ErrMalformed, at+"/signals/"+strconv.Itoa(i)+": a counter pattern that is not one")
			}
			matched := false
			for _, sig := range g.Signals {
				if ok, _ := path.Match(p, sig.ID); ok {
					matched, mine[sig.ID] = true, true
					if !sig.Counter() {
						return refusal(hardwareFile, ErrMalformed,
							at+"/signals/"+strconv.Itoa(i)+": a counter pattern matching a signal that is not a counter")
					}
				}
			}
			if !matched {
				return refusal(hardwareFile, ErrReference,
					at+"/signals/"+strconv.Itoa(i)+": a counter pattern that matches no signal")
			}
		}
		for sig := range mine {
			if held[sig] {
				return refusal(hardwareFile, ErrMalformed, at+"/signals: a signal two counter rows hold")
			}
			held[sig] = true
		}
	}
	return nil
}

// chartRegions are the regions a statechart may hold.
var chartRegions = []string{statekey.PowerRegion, statekey.BootProgress, statekey.Activation}

// checkCharts requires each computer to have a chart with a power region, a chart's parents to have one and to run node,
// then computer, then component, with no cycle, its regions to be known ones, each once, and so its parent events and
// actions.
func checkCharts(h *Hardware) error {
	for _, c := range slices.Sorted(maps.Keys(h.Computers)) {
		if !slices.Contains(h.Statechart[c].Regions, statekey.PowerRegion) {
			return reference("/computers/"+fault.Key(c), "a computer with no power region in the statechart")
		}
	}
	for _, c := range slices.Sorted(maps.Keys(h.Statechart)) {
		chart, at := h.Statechart[c], "/statechart/"+fault.Key(c)
		_, isComputer := h.Computers[c]
		_, isComponent := h.Components[c]
		_, parentComputer := h.Computers[chart.Parent]
		_, parentComponent := h.Components[chart.Parent]
		switch {
		case !isComputer && !isComponent:
			return refusal(hardwareFile, ErrReference, at+": a statechart for something the model does not hold")
		case chart.Parent != "" && !parentComputer && !parentComponent:
			return refusal(hardwareFile, ErrReference, at+"/parent: something the model does not hold")
		case isComputer && chart.Parent != "", chart.Parent == c:
			return refusal(hardwareFile, ErrMalformed, at+"/parent: a statechart parent out of order")
		}
		if _, ok := h.Statechart[chart.Parent]; chart.Parent != "" && !ok {
			return reference(at+"/parent", "a part with no statechart of its own")
		}
		for p, seen := chart.Parent, 0; p != ""; p, seen = h.Statechart[p].Parent, seen+1 {
			if p == c || seen > len(h.Statechart) {
				return refusal(hardwareFile, ErrMalformed, at+"/parent: a statechart parent cycle")
			}
		}
		if err := cmp.Or(fault.Each("regions", chart.Regions, func(r string) error { return word("", r, chartRegions) }),
			once("regions", chart.Regions), fault.Values("parentEvents", chart.ParentEvents, func(ev, act string) error {
				return cmp.Or(word("", ev, Events), word("", act, slices.Concat([]string{Propagate}, Events)))
			})); err != nil {
			return refusedBy(hardwareFile, fault.Below(err, at))
		}
	}
	return nil
}

// The most POST states a host steps through, and the longest any host or controller timing may be.
const maxPost, maxTiming = 64, 24 * time.Hour

// The serial ports a host's console can be on.
var consolePorts = []string{FirstPort, SecondPort}

// DefaultComplete is the state that completes the boot of a host whose Complete is left out.
const DefaultComplete = "SystemHardwareInitializationComplete"

// checkHosts holds each host's timings to a computer the hardware has, each at most a day and none below zero (a
// stated delay or boot is over zero: where there is none, it is left out), its console to a port it has, its
// POST to states named once and apart from the one that completes the boot, none of them the state of no boot, and each
// controller's boot alike.
func checkHosts(h *Hardware) error {
	const outOfBounds = "not over zero and at most 24h"
	stated := func(d *time.Duration) bool { return d == nil || *d > 0 && *d <= maxTiming }
	for _, c := range slices.Sorted(maps.Keys(h.Hosts)) {
		host, at := h.Hosts[c], "/hosts/"+fault.Key(c)
		if _, ok := h.Computers[c]; !ok {
			return refusal(hardwareFile, ErrReference, at+": a host for something that is not a computer")
		}
		held := func(at, state string) error {
			own := state != statekey.BootNone && statekey.Own(statekey.Region(c, statekey.BootProgress), state) == nil
			return refuse(!own, at, "the state of a boot that has not begun")
		}
		seen := map[string]bool{cmp.Or(host.Complete, DefaultComplete): true}
		if err := cmp.Or(refuse(len(host.Post) > maxPost, "/post", "more than 64 states"),
			refuse(!stated(host.ShutdownTime), "/shutdownTime", outOfBounds),
			refuse(!stated(host.PowerTime), "/powerTime", outOfBounds),
			word("/resetWhenOff", host.ResetWhenOff, []string{"", ResetStarts}),
			held("/complete", host.Complete), held("/noBoot", host.NoBoot),
			word("/consolePort", host.ConsolePort, slices.Concat([]string{""}, consolePorts)),
			fault.Each("post", host.Post, func(s PostStep) error {
				twice := seen[s.State]
				seen[s.State] = true
				return cmp.Or(refuse(s.State == "", "/state", "a POST state unnamed"),
					refuse(twice, "/state", "a state named twice"), held("/state", s.State),
					refuse(s.For < 0 || s.For > maxTiming, "/for", "outside 0s to 24h"))
			})); err != nil {
			return refusedBy(hardwareFile, fault.Below(err, at))
		}
		if host.NoBoot != "" && seen[host.NoBoot] {
			return refusal(hardwareFile, ErrMalformed, at+"/noBoot: a no-boot state that is a POST state")
		}
		if s := host.Settings; s != nil && !slices.Contains(h.Components[s.Part].Firmware, s.Firmware) {
			return refusal(hardwareFile, ErrReference, at+"/settings: settings held by no firmware of a part")
		}
		if err := h.checkInstall(c); err != nil {
			return refusedBy(hardwareFile, fault.Below(err, at+"/install"))
		}
	}
	return refusedBy(hardwareFile, fault.Values("wiring", h.Wiring, func(_ string, w Wiring) error {
		return refuse(!stated(w.Boot), "/boot", outOfBounds)
	}))
}

// KeepsReading says whether a part that is out leaves its signal id at what it last read.
func (h *Hardware) KeepsReading(id string) bool {
	return slices.ContainsFunc(h.Faults.KeptReadings, func(p string) bool { ok, _ := path.Match(p, id); return ok })
}

// checkKeptReadings holds each pattern to a signal of a part, as nothing else can be out.
func (h *Hardware) checkKeptReadings() error {
	const key = "keptReadings"
	return cmp.Or(once(key, h.Faults.KeptReadings), fault.Each(key, h.Faults.KeptReadings, func(p string) error {
		if _, err := path.Match(p, ""); err != nil {
			return refuse(true, "", "a pattern that is not one")
		}
		for id := range h.Signals {
			part, _, _ := strings.Cut(id, ".")
			if ok, _ := path.Match(p, id); ok && h.has(part) {
				return nil
			}
		}
		return &fault.Error{Kind: ErrReference, Why: "a pattern that fits no signal of a part"}
	}))
}

// checkFaults checks what a platform says its faults do: an outcome of a reseat with power that is one, and events a
// part goes through, each named once.
func checkFaults(f Faults) error {
	events := func(key string, evs []string) error {
		return cmp.Or(fault.Each(key, evs, func(ev string) error { return word("", ev, Events) }), once(key, evs))
	}
	return cmp.Or(word("/poweredReseat", f.PoweredReseat, []string{"", ReseatClears, ReseatMisseats, ReseatUnchanged}),
		events("conditionClearedOn", f.ConditionClearedOn), events("keptClearedOn", f.KeptClearedOn))
}
