// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/literal"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/start/quantity"
)

// shape is what the capture shows of the machine, as the files are made of it.
type shape struct {
	name, tree string
	defects    []platform.Defect // the defects the capture's entry declares: other trees', and those of the bodies no set does
	machine    string            // the machine written beside the tree, which its set lists beside the capture
	family     string
	level      string // the BMC's level
	image      importer.Image
	keyed      bool // the family's key reads the image, so the set states it
	relays     []relay
	systems    []system
	unbound    []Odd // the systems that show a power state and that no row is written for
	firmware   *firmware
	signals    []ownSignal
	states     []string // the named states the capture records, which its entry tags
	unit       string   // the unit the capture records it is of, which its entry tags
	off        bool     // whether the capture shows the host off
}

// relay is a relayed controller the capture shows, at the level it shows; a dark one answered nothing, so no capture shows
// its level and the one it is given stands in.
type relay struct {
	id, level string
	dark      bool
}

// system is one computer system the capture holds, by the controller that answered it.
type system struct {
	path, controller string
	boot             string // the boot progress's last state, if the capture shows one
}

// firmware is where the BMC's image is named, and how.
type firmware struct{ at, text string }

// ownSignal is a measure the capture shows, the controller that answers it, and a signal that holds it, of the kind that the
// capture proves.
type ownSignal struct {
	id, place, value, controller string
	kind                         platform.SignalKind
}

var (
	systemPath = regexp.MustCompile(`^/redfish/v1/Systems/[^/]+/?$`)
	slug       = regexp.MustCompile(`[^a-z0-9]+`)
	// postStages are the boot progress states the Redfish schema names that a boot passes through before it ends.
	postStages = []string{"PrimaryProcessorInitializationStarted", "BusInitializationStarted", "MemoryInitializationStarted",
		"SecondaryProcessorInitializationStarted", "PCIResourceConfigStarted", "SystemHardwareInitializationComplete",
		"OSBootStarted"}
)

// shapeOf reads what the files are made of from the capture and the family's rules for it.
func shapeOf(o *opened, req Request) (*shape, error) {
	s := o.store
	rules := o.rules()
	sh := &shape{name: o.name, tree: req.Platform, family: s.Family(), level: "L1"}
	if img, ok := s.Image(); ok {
		sh.image = img
		if naming.Valid(img.Version) {
			sh.level = img.Version
		}
	}
	if len(o.unread()) > 0 {
		return nil, ErrKey
	}
	sh.keyed = rules.Key.Image.Pattern != ""
	var err error
	answers := s.Resources()
	if sh.relays, err = relaysOf(o, answers); err != nil {
		return nil, err
	}
	rs := quantity.Of(s.Lent())
	sh.systems, sh.unbound = systemsOf(rs)
	sh.firmware = firmwareOf(rules, rs)
	sh.signals = signalsOf(rs, rules.Aliases)
	sh.states, sh.unit = slices.Sorted(slices.Values(o.rep.States)), o.rep.Unit
	hosts := s.HostState()
	sh.off = len(sh.systems) > 0 && !slices.ContainsFunc(sh.systems, func(x system) bool { return hosts[x.path] != "Off" })
	return sh, nil
}

// declaring adds the declarations of the bodies no set declares to the shape's defects, in the order of their paths, and says
// whether each is at a path a set can declare as it stands.
func (sh *shape) declaring(us []importer.Undeclared) bool {
	for _, u := range us {
		if !scenariofile.DefectPathOK(u.At) {
			return false
		}
		sh.defects = append(sh.defects, platform.Defect{Path: u.At, Breaks: u.Breaks})
	}
	slices.SortFunc(sh.defects, func(a, b platform.Defect) int { return strings.Compare(a.Path, b.Path) })
	return true
}

// relaysOf are the relayed controllers the tree holds of the capture, whose answers are given: those that answered in it, and
// those dark in it, of which it shows a trace and no answer. A relay the profile names that the capture shows no trace of is of
// a machine without one. One that answered and that the profile the capture's image selects does not relay, no tree admits.
func relaysOf(o *opened, answers []importer.Resource) ([]relay, error) {
	s := o.store
	p := o.selected()
	for _, r := range answers {
		// A controller answered where it gave a body strict JSON refuses, as a start counts it, though nothing is read of it.
		if c := ownerOf(r); c != string(answerer.BMC) {
			if _, ok := p.Relays[c]; !ok {
				return nil, ErrRelays
			}
		}
	}
	var out []relay
	for _, id := range slices.Sorted(maps.Keys(p.Relays)) {
		shown := s.Relay(o.rules(), id)
		if shown == importer.Absent {
			continue
		}
		if !naming.Valid(id) {
			return nil, ErrCapture
		}
		// A relay that answered is at the level its family's key reads, the one a tree's entry must give it.
		r := relay{id: id, level: "L1", dark: shown == importer.Dark}
		if !r.dark {
			img, _ := s.RelayImage(id)
			r.level = img.Version
		}
		out = append(out, r)
	}
	return out, nil
}

// systemsOf are the computer systems the answers hold that give their power, the BMC's first, each at the path that the capture
// keeps, and those that show a power state that no row can bind.
func systemsOf(rs []quantity.Resource) (out []system, unbound []Odd) {
	held := map[string]bool{}
	for _, r := range rs {
		held[r.Path] = true
	}
	for _, r := range rs {
		// Where both forms of a path answered, the one without the slash is the one read.
		if bare, slashed := strings.CutSuffix(r.Path, "/"); !systemPath.MatchString(r.Path) || slashed && held[bare] {
			continue
		}
		power, shows := textAt(r.Body, "/PowerState")
		if !shows {
			continue
		}
		if power != "On" && power != "Off" {
			unbound = append(unbound, Odd{shown(r.Path), "its power state is neither On nor Off"})
			continue
		}
		if !quantity.Literal(platform.StatedRow{Stated: true, At: r.Path + "#/PowerState", Source: "host.power"}) {
			unbound = append(unbound, Odd{shown(r.Path), "its path is one that no row can name"})
			continue
		}
		sys := system{path: r.Path, controller: r.Controller}
		// A boot completes at the last state only where the host is on and past its POST: a host that is off shows the
		// state it was left at, and one mid-POST a stage its boot goes through.
		b, ok := textAt(r.Body, "/BootProgress/LastState")
		if ok && power == "On" && quantity.BootState("host", b) && !slices.Contains(postStages, b) {
			sys.boot = b
		}
		out = append(out, sys)
	}
	slices.SortFunc(out, func(a, b system) int {
		rank := func(x system) int {
			if x.controller == string(answerer.BMC) {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.path, b.path))
	})
	return out, unbound
}

// firmwareOf is where the answers name the BMC's image, where the family's key reads one.
func firmwareOf(rules profile.CaptureRules, rs []quantity.Resource) *firmware {
	k := rules.Key.Image
	at := rules.Roles[k.Role]
	if k.Pattern == "" || at == "" || k.Pointer == "" {
		return nil
	}
	bodies := map[string][]byte{}
	for _, r := range rs {
		bodies[r.Path] = r.Body
	}
	if _, ok := bodies[at]; !ok {
		at = strings.TrimSuffix(at, "/") + "/" // the key reads its member in either form of its path
	}
	if text, ok := imageTextAt(bodies[at], k.Pointer); ok {
		return &firmware{at: at + "#" + k.Pointer, text: text}
	}
	return nil
}

// signalsOf are the measures the capture shows as a signal each, at the value signalValue gives the reading, in the order
// of the table, up to the bound.
func signalsOf(rs []quantity.Resource, aliases profile.Aliases) []ownSignal {
	var out []ownSignal
	seen := map[string]bool{}
	owners := map[string]string{}
	for _, r := range rs {
		owners[r.Path] = r.Controller
	}
	for _, q := range quantity.Aliases(rs, aliases).Quantities {
		if q.Kind != quantity.Gauge && q.Kind != quantity.Discrete || len(out) == signalBound() {
			continue
		}
		value, _ := readingOf(rs, q)
		if value == "" {
			continue
		}
		id, ok := signalName(q.ID(), func(id string) bool { return seen[id] })
		if !ok {
			continue
		}
		seen[id] = true
		path, _, _ := strings.Cut(q.ID(), "#")
		out = append(out, ownSignal{id: id, place: q.ID(), value: value, controller: owners[path], kind: q.Signal})
	}
	return out
}

// definition is the definition of a signal that reads from, with its kind where there is one.
func definition(from string, kind platform.SignalKind) Map {
	out := Map{{"from", from}}
	if kind != "" {
		out = append(out, Member{"kind", string(kind)})
	}
	return out
}

// What keeps a reading from a signal, by its shape.
const (
	notNumber    = "the reading is no number: say what it shows"
	nullReading  = "the reading is null, so the capture shows no value: give the signal one"
	tooWide      = "the reading has more digits than a signal can hold: give the signal a value by hand"
	pastExponent = "the reading's exponent form is past what a signal holds and gives back as captured: " +
		"give the signal a value by hand"
)

// signalValue is the value of a signal that holds the reading text, or why none does: a number a signal can be as it
// stands, and one in exponent form as the plain decimal that is written back as the capture has it, or where that is past a
// plain signal, as the signal fixed at it. A quoted literal is written back in no exponent form.
func signalValue(text string, quoted bool) (string, string) {
	if isNumber(text) {
		return text, ""
	}
	switch {
	case text == "null" && !quoted:
		return "", nullReading
	case !platform.Decimal.MatchString(text):
		return "", notNumber
	case !strings.ContainsAny(text, "eE"):
		return "", tooWide
	}
	if v, ok := literal.Plain(text); ok && !quoted {
		if isNumber(v) {
			return v, ""
		}
		if fixed, ok := signal.Fixed(text); ok {
			return fixed, ""
		}
	}
	return "", pastExponent
}

// isNumber says whether text is a plain number as a definition takes one.
func isNumber(text string) bool {
	_, _, ok := signal.Number(text)
	return ok
}

// readingOf is signalValue of the measure q, as the body of its resource holds it.
func readingOf(rs []quantity.Resource, q quantity.Quantity) (string, string) {
	quoted := false
	if !isNumber(q.Value) {
		path, pointer, _ := strings.Cut(q.ID(), "#")
		if i := slices.IndexFunc(rs, func(r quantity.Resource) bool { return r.Path == path }); i >= 0 {
			_, quoted = textAt(rs[i].Body, pointer)
		}
	}
	return signalValue(q.Value, quoted)
}

// signalName is the id of the signal that holds the measure at place: a chassis signal named from the place's path and
// pointer, numbered on from 2 past any id taken, and whether one is free. A pattern can take every number, so the
// numbers tried are bounded.
func signalName(place string, taken func(string) bool) (string, bool) {
	name := strings.Trim(slug.ReplaceAllString(strings.ToLower(strings.TrimPrefix(place, "/redfish/v1/")), "-"), "-")
	name = name[:min(len(name), 96)]
	base := strings.TrimRight(name[:min(len(name), 90)], "-")
	for n := 2; taken("chassis." + name); n++ {
		if n > signalBound()+1 {
			return "", false
		}
		name = base + "-" + strconv.Itoa(n)
	}
	return "chassis." + name, true
}
