// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"math/big"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
)

// Kind is what a quantity is.
type Kind string

const (
	Gauge    Kind = "gauge"    // a reading that moves both ways
	Counter  Kind = "counter"  // a reading that only grows, energy included
	Discrete Kind = "discrete" // a sensor's number that names a state, not a measure
	Enum     Kind = "enum"     // a string that names a state
	Bool     Kind = "bool"
	Duration Kind = "duration" // an ISO 8601 duration
)

// Placement is the rule that placed a quantity's alias, or made it a quantity.
type Placement string

const (
	SensorRule   Placement = "sensor-reading"  // a sensor resource's reading
	NumberRule   Placement = "sensor-number"   // a legacy member, joined to the sensor of its chassis with its number
	ClashRule    Placement = "number-clash"    // one of a number that sensors of its chassis give, none told to be its own
	SourceRule   Placement = "data-source"     // a reading beside the DataSourceUri that names its sensor
	PropertyRule Placement = "metric-property" // a report entry, joined to the quantity its MetricProperty names
	TargetRule   Placement = "report-target"   // the property a report entry names, a quantity of its own
	UnjoinedRule Placement = "unjoined"        // a measured reading that joins nothing, a gauge of its own
	StateRule    Placement = "schema-state"    // a property the schema says names a state: power, health state, link
	MemberRule   Placement = "membership"      // a collection's member, listed while the state it names is not Absent
	WildcardRule Placement = "wildcard"        // a value a report definition's wildcard expands to
	IdentityRule Placement = "identity"        // a serial number, joined to every place that shows the same one
	FirmwareRule Placement = "firmware"        // a firmware entry's version, the active image of the part it relates to
	StatedRule   Placement = "stated"          // a hand-written row
)

// Resource is one captured body, the path it was captured at and the controller that answered it, which is never
// empty: an importer names the exposing controller where the split names none.
type Resource struct {
	Path       string
	Body       []byte
	Controller string
}

// Place is one property of one resource that shows a quantity, the surface it shows it on and the rule that placed
// it. At is a report entry's captured Timestamp, and empty elsewhere.
type Place struct {
	Path, Pointer string
	Surface       profile.Surface
	At, Held      string // a report entry's captured Timestamp and value
	Rule          Placement
	// Apart says the place was captured reading another value than its quantity's first place, read at another
	// instant of the crawl.
	Apart bool
}

func byPlace(x, y Place) int {
	return cmp.Or(strings.Compare(x.Path, y.Path), strings.Compare(x.Pointer, y.Pointer))
}

// Quantity is one physical quantity and every place the capture shows it.
type Quantity struct {
	Kind Kind
	// Signal is the kind of a signal that holds it, "" where the capture does not prove one: by the type and the units at the
	// first place, or the unit in that property's name, and with no other place that shows another.
	Signal platform.SignalKind
	Value  string  // the captured value at its first place: a string's text, or any other literal as written
	Places []Place // its authoritative alias first, then the rest by path and pointer
}

// ID names the quantity by its authoritative alias.
func (q Quantity) ID() string { return q.Places[0].Path + "#" + q.Places[0].Pointer }

// Table is a capture's alias table, its quantities by ID.
type Table struct {
	Quantities []Quantity
}

// maxScalars bounds the scalars of one body the table reads; totalBound and totalByteBound bound, by count and by
// bytes, those it keeps of every body.
const maxScalars = 1 << 16

const totalBound, totalByteBound = 1 << 20, 64 << 20

// The readings the legacy Thermal and Power resources, and ThermalMetrics, give: each array member stands at its
// index.
var (
	legacyReadings = map[string]*regexp.Regexp{
		"#Thermal.": regexp.MustCompile(`^/(Temperatures/[0-9]+/ReadingCelsius|Fans/[0-9]+/Reading)$`),
		"#Power.": regexp.MustCompile(`^/(Voltages/[0-9]+/ReadingVolts|` +
			`PowerSupplies/[0-9]+/(PowerInputWatts|PowerOutputWatts|LineInputVoltage)|` +
			`PowerControl/[0-9]+/(PowerConsumedWatts|PowerMetrics/(Min|Max|Average)ConsumedWatts))$`),
	}
	listedReading = regexp.MustCompile(`^/TemperatureReadingsCelsius/[0-9]+/Reading$`)
	reportEntry   = regexp.MustCompile(`^/MetricValues/[0-9]+/MetricProperty$`)
	memberRef     = regexp.MustCompile(`^/Members/[0-9]+/@odata\.id$`)
	wildcardValue = regexp.MustCompile(`^/Wildcards/[0-9]+/Values/[0-9]+$`)
	fanUnits      = regexp.MustCompile(`^/Fans/[0-9]+/ReadingUnits$`)
	partSerial    = regexp.MustCompile(`^(/(PowerSupplies|Assemblies)/[0-9]+)?/SerialNumber$`)
)

// parts are the resource types that describe a part, whose serial number is the part's: a certificate's, say, is not.
var parts = map[string]bool{"Assembly": true, "Battery": true, "Chassis": true, "ComputerSystem": true, "Drive": true,
	"Fan": true, "Memory": true, "NetworkAdapter": true, "PCIeDevice": true, "Power": true, "PowerSupply": true,
	"Processor": true, "Storage": true, "StorageController": true, "Switch": true}

// states are the top-level properties a schema says name a state: a power region, a health state, a link's state
// or an indicator's.
var states = map[string]bool{"/PowerState": true, "/Status/State": true, "/LinkStatus": true, "/LinkState": true,
	"/IndicatorLED": true}

// ruled are the names of the scalars a rule reads, whatever the body's type: the table keeps no other. The type and
// a sensor's reading type and units are read at the top of a body only.
var (
	ruled = map[string]bool{"Reading": true, "SensorNumber": true, "DataSourceUri": true, "MetricProperty": true,
		"MetricValue": true, "Timestamp": true, "ReadingCelsius": true, "ReadingVolts": true, "PowerInputWatts": true,
		"PowerOutputWatts": true, "LineInputVoltage": true, "PowerConsumedWatts": true, "MinConsumedWatts": true,
		"MaxConsumedWatts": true, "AverageConsumedWatts": true}
	topRuled = map[string]bool{"/@odata.type": true, "/ReadingType": true, "/ReadingUnits": true, "/ReadingBasis": true,
		"/PowerState": true, "/Status/State": true, "/LinkStatus": true, "/LinkState": true, "/IndicatorLED": true,
		"/SerialNumber": true}
)

func kept(p []byte) bool {
	name := p[bytes.LastIndexByte(p, '/')+1:]
	// Each pattern is tried only at a pointer that can match it, as this is asked of every scalar of a capture.
	return ruled[string(name)] || topRuled[string(p)] || string(name) == "@odata.id" && memberRef.Match(p) ||
		string(name) == "SerialNumber" && partSerial.Match(p) || string(name) == "ReadingUnits" && fanUnits.Match(p) ||
		bytes.HasPrefix(p, []byte("/Wildcards/")) && wildcardValue.Match(p)
}

// Scalar is one scalar of a body: its kind as jsontext names it, and its text, a string's unquoted.
type Scalar struct {
	Kind byte
	Text string
}

type body struct {
	path, typ string
	pointers  []string          // the scalars kept, in the order written
	at        map[string]Scalar // by pointer
	kept      int               // how many scalars it keeps
	bytes     int               // and their pointers' and texts' bytes
}

type builder struct {
	bodies  map[string]*body
	qs      map[string]*Quantity
	of      map[string]string   // each place's quantity, by path#pointer
	numbers map[string][]string // the sensor quantities of a chassis, by chassis and sensor number, in path order
	aside   map[string]string   // the names that tell sensors of one number apart, by path#pointer
	serials map[string][]Place  // the places of each serial number a part shows, by the serial
	number  string              // the pointer at which the family's sensor resources give their number; none joins none
}

// Aliases builds the alias table of rs. A body it cannot read, or that holds more than its bound, shows no quantity;
// nor does any body, by path, after those that reach the bound of what is kept of them all.
//
// A sensor resource's reading is a quantity of its own: a counter where it reads energy, a gauge where it names its
// type and units, and discrete where it names neither. A legacy member joins the sensor of its chassis with its
// sensor number, or of several, as two owners of sensors give, the one its name, its unit or its value tells, and none where
// nothing does, or where each is of another unit. A reading beside a DataSourceUri joins the sensor that names, and a
// report entry joins the quantity at its MetricProperty, or the sensor that names by its path alone. A measured reading
// that joins nothing is a gauge of its own, and a report entry's property that is no place yet is a quantity of its own,
// of a kind the capture does not show. The family's aliases say where a sensor resource gives its number, which a legacy
// member joins it by; with none, no legacy member joins a sensor.
func Aliases(rs []Resource, rules profile.Aliases) Table {
	b := &builder{bodies: map[string]*body{}, qs: map[string]*Quantity{}, of: map[string]string{},
		numbers: map[string][]string{}, aside: map[string]string{}, serials: map[string][]Place{}, number: rules.SensorNumber}
	keep := map[string]bool{}
	if b.number != "" {
		keep[b.number] = true
	}
	byPath := slices.SortedFunc(slices.Values(rs), func(x, y Resource) int { return strings.Compare(x.Path, y.Path) })
	var order []*body
	count, size := 0, 0
	fits := func(bd *body) bool {
		count, size = count+bd.kept, size+bd.bytes
		return count <= maxTotal && size <= maxTotalBytes
	}
	for _, r := range byPath {
		bd, ok := read(r, keep)
		if !ok {
			continue
		}
		if !fits(bd) {
			break
		}
		b.bodies[r.Path] = bd
		order = append(order, bd)
	}
	// A second read keeps the scalars report entries name that no rule reads.
	named := b.named()
	for _, r := range byPath {
		was, ok := b.bodies[r.Path]
		if want := named[r.Path]; ok && len(want) > 0 {
			maps.Copy(want, keep)
			bd, _ := read(r, want)
			count, size = count-was.kept, size-was.bytes
			if !fits(bd) {
				break
			}
			*was = *bd
		}
	}
	for _, bd := range order {
		b.sensor(bd)
	}
	b.tell(byPath)
	for _, bd := range order {
		b.readings(bd)
	}
	for _, bd := range order {
		b.states(bd)
	}
	b.identities()
	for _, bd := range order {
		b.members(bd)
	}
	for _, bd := range order {
		b.entries(bd)
	}
	var t Table
	for _, id := range slices.Sorted(maps.Keys(b.qs)) {
		q := b.qs[id]
		slices.SortFunc(q.Places[1:], byPlace)
		q.Signal = b.signalOf(q.Places)
		t.Quantities = append(t.Quantities, *q)
	}
	return t
}

// named are the pointers report entries name that the first read did not keep, by path.
func (b *builder) named() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, bd := range b.bodies {
		if !strings.HasPrefix(bd.typ, "#MetricReport.") {
			continue
		}
		for _, p := range bd.pointers {
			prop := bd.at[p]
			path, pointer, ok := strings.Cut(prop.Text, "#")
			path = Linked(b.bodies, path)
			target, held := b.bodies[path]
			if !reportEntry.MatchString(p) || prop.Kind != '"' || !ok || !held {
				continue
			}
			if _, kept := target.at[pointer]; !kept {
				if out[path] == nil {
					out[path] = map[string]bool{}
				}
				out[path][pointer] = true
			}
		}
	}
	return out
}

// Scalars are the scalars of r by pointer that a rule reads or want names, and whether its body reads within the bound.
func Scalars(r Resource, want map[string]bool) (map[string]Scalar, bool) {
	bd, ok := read(r, want)
	if !ok {
		return nil, false
	}
	return bd.at, true
}

func read(r Resource, want map[string]bool) (*body, bool) {
	bd := &body{path: r.Path, at: map[string]Scalar{}}
	err := jsondoc.VisitScalars(r.Body, maxScalars, func(p []byte, kind byte, at jsondoc.Span) error {
		if !kept(p) && !want[string(p)] {
			return nil
		}
		raw := r.Body[at.Start:at.End]
		text := string(raw)
		if kind == '"' {
			u, err := jsontext.AppendUnquote(nil, raw)
			if err != nil {
				return err
			}
			text = string(u)
		}
		pointer := string(p)
		bd.pointers = append(bd.pointers, pointer)
		bd.at[pointer] = Scalar{kind, text}
		bd.kept, bd.bytes = bd.kept+1, bd.bytes+len(pointer)+len(text)
		return nil
	})
	if err != nil {
		return nil, false
	}
	if t := bd.at["/@odata.type"]; t.Kind == '"' {
		bd.typ = t.Text
	}
	return bd, true
}

func (b *builder) sensor(bd *body) {
	reading := bd.at["/Reading"]
	if !strings.HasPrefix(bd.typ, "#Sensor.") || reading.Kind != '0' {
		return
	}
	rt, ru := bd.at["/ReadingType"], bd.at["/ReadingUnits"]
	// A BMC may omit or null the type and still give units: the units then say the reading is a measure.
	measure := ru.Kind == '"' && (rt.Kind == '"' || (rt.Kind == 0 || rt.Kind == 'n') && ru.Text != "")
	kind := Discrete
	switch {
	case measure && (strings.HasPrefix(rt.Text, "Energy") || energyUnits[ru.Text]):
		kind = Counter
	case measure:
		kind = Gauge
	}
	id := b.add(Place{Path: bd.path, Pointer: "/Reading", Surface: profile.SensorReading, Rule: SensorRule}, kind,
		reading.Text)
	if n := bd.at[b.number]; n.Kind == '0' && chassis(bd.path) != "" {
		key := chassis(bd.path) + " " + n.Text
		b.numbers[key] = append(b.numbers[key], id)
	}
}

// signalOf is the kind of a signal that all of places show, the first of which has to show one.
func (b *builder) signalOf(places []Place) platform.SignalKind {
	kind := b.shown(places[0])
	for _, p := range places[1:] {
		if k := b.shown(p); k != "" && k != kind {
			return ""
		}
	}
	return kind
}

// shown is the kind that the place p shows of a signal, "" for none.
func (b *builder) shown(p Place) platform.SignalKind {
	bd := b.bodies[p.Path]
	fan, reads := strings.CutSuffix(p.Pointer, "/Reading")
	switch {
	case p.Rule == SensorRule && !slices.Contains([]string{"", "Zero"}, textOf(bd.at["/ReadingBasis"])):
		return "" // a difference, or what is left to a limit
	case p.Rule == SensorRule:
		return platform.KindOfReading(textOf(bd.at["/ReadingType"]), textOf(bd.at["/ReadingUnits"]))
	case reads && fanUnits.MatchString(fan+"/ReadingUnits") && p.Surface == profile.Legacy:
		return platform.KindOfReading("", textOf(bd.at[fan+"/ReadingUnits"]))
	}
	return platform.KindOfPointer(p.Pointer)
}

// textOf is the text of a string, "" for any other scalar.
func textOf(s Scalar) string {
	if s.Kind != '"' {
		return ""
	}
	return s.Text
}

// tell reads aside what may tell the sensors of one chassis and number apart, and the legacy members that give the number:
// their names. A capture whose numbers name one sensor each is read no further.
func (b *builder) tell(rs []Resource) {
	want := map[string]map[string]bool{}
	for _, ids := range b.numbers {
		for _, id := range ids {
			if path, _, _ := strings.Cut(id, "#"); len(ids) > 1 {
				want[path] = map[string]bool{"/Name": true}
			}
		}
	}
	if len(want) == 0 {
		return
	}
	for path, bd := range b.bodies {
		if legacyPattern(bd.typ) == nil {
			continue
		}
		for _, p := range bd.pointers {
			member, ok := strings.CutSuffix(p, "/SensorNumber")
			if !ok || len(b.numbers[chassis(path)+" "+bd.at[p].Text]) < 2 {
				continue
			}
			if want[path] == nil {
				want[path] = map[string]bool{}
			}
			want[path][member+"/Name"], want[path][member+"/FanName"] = true, true
		}
	}
	for _, r := range rs {
		if want[r.Path] == nil {
			continue
		}
		bd, ok := read(r, want[r.Path])
		if !ok {
			continue
		}
		for p := range want[r.Path] {
			if lit := bd.at[p]; lit.Kind == '"' {
				b.aside[r.Path+"#"+p] = lit.Text
			}
		}
	}
}

// legacyUnits are the units of the readings that a legacy member gives in its own name; a fan gives its beside it.
var legacyUnits = map[string]string{"ReadingCelsius": "Cel", "ReadingVolts": "V", "LineInputVoltage": "V",
	"PowerInputWatts": "W", "PowerOutputWatts": "W"}

// unit is a reading's unit as a sensor writes it, of a sensor's or a fan's.
func unit(text string) string {
	switch text {
	case "RPM":
		return "{rev}/min"
	case "Percent":
		return "%"
	}
	return text
}

// otherUnit says whether two units, each as unit gives it, are of two readings. One in a form that no kind has tells nothing.
func otherUnit(a, b string) bool {
	known := func(u string) bool { return u == "%" || platform.KindOfReading("", u) != "" }
	return a != b && known(a) && known(b)
}

// folded is a name without its case, spaces and marks, which one sensor's differ by from surface to surface.
func folded(name string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, name)
}

// sensorOf is the one of the sensors ids that the reading lit, at name of the member of the legacy body bd, is of; "" where
// there is none or nothing tells which. None of another unit is, and then, of several, what they share with the member tells:
// a name, then a unit, then the value captured, which both may have moved from since. Those left are one where they are
// one id of several collections.
func (b *builder) sensorOf(ids []string, bd *body, member, name string, lit Scalar) string {
	pathOf := func(id string) string { return strings.TrimSuffix(id, "#/Reading") }
	idOf := func(id string) string { return folded(path.Base(pathOf(id))) }
	unitOf := func(id string) string { return unit(b.bodies[pathOf(id)].at["/ReadingUnits"].Text) }
	at := bd.path + "#" + member
	own := cmp.Or(legacyUnits[name], unit(textOf(bd.at[member+"/ReadingUnits"])))
	names := []string{folded(b.aside[at+"/Name"]), folded(b.aside[at+"/FanName"])}
	left := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return otherUnit(unitOf(id), own) })
	if len(left) < 2 {
		return strings.Join(left, "")
	}
	for _, shares := range []func(id string) bool{
		func(id string) bool {
			return slices.ContainsFunc([]string{idOf(id), folded(b.aside[pathOf(id)+"#/Name"])}, func(n string) bool {
				return n != "" && slices.Contains(names, n)
			})
		},
		func(id string) bool { return own != "" && unitOf(id) == own },
		func(id string) bool { return sameReading(b.qs[id].Value, lit.Text) },
	} {
		if slices.ContainsFunc(left, shares) {
			left = slices.DeleteFunc(left, func(id string) bool { return !shares(id) })
		}
	}
	if len(left) == 0 || slices.ContainsFunc(left, func(id string) bool { return idOf(id) != idOf(left[0]) }) {
		return ""
	}
	return left[0]
}

// A report target's number counts where its name does: a count, bytes, or a lifetime or PCIe error total. A
// duration is ISO 8601's, with at least one part.
var (
	counted  = regexp.MustCompile(`(Count|Bytes)$|(^|/)(LifeTime|PCIeErrors)/`)
	duration = regexp.MustCompile(`^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?` +
		`(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+(?:\.[0-9]+)?S)?)?$`)
)

// targetKind is the kind of a report target's quantity, from its literal and its name.
func targetKind(pointer string, lit Scalar) Kind {
	switch {
	case lit.Kind == 't' || lit.Kind == 'f':
		return Bool
	case lit.Kind == '"' && duration.MatchString(lit.Text) && lit.Text != "P" && !strings.HasSuffix(lit.Text, "T"):
		return Duration
	case lit.Kind == '"':
		return Enum
	case counted.MatchString(pointer):
		return Counter
	}
	return Gauge
}

var energyUnits = map[string]bool{"J": true, "kJ": true, "Wh": true, "kWh": true, "kW.h": true}

// readings places a body's legacy members and listed readings, each joined to its sensor or a gauge of its own.
func (b *builder) readings(bd *body) {
	legacy := legacyPattern(bd.typ)
	for _, p := range bd.pointers {
		lit := bd.at[p]
		switch {
		case legacy != nil && legacy.MatchString(p) && lit.Kind == '0':
			seg := strings.SplitN(p, "/", 4) // "", the array, the index, the reading
			n := bd.at["/"+seg[1]+"/"+seg[2]+"/SensorNumber"]
			place := Place{Path: bd.path, Pointer: p, Surface: profile.Legacy, Rule: NumberRule}
			var ids []string
			if n.Kind == '0' {
				ids = b.numbers[chassis(bd.path)+" "+n.Text]
			}
			if id := b.sensorOf(ids, bd, "/"+seg[1]+"/"+seg[2], seg[3], lit); id != "" {
				place.Apart = !sameReading(b.qs[id].Value, lit.Text)
				b.join(id, place)
				continue
			}
			place.Rule = UnjoinedRule
			if len(ids) > 0 {
				place.Rule = ClashRule
			}
			b.add(place, Gauge, lit.Text)
		case strings.HasSuffix(p, "/DataSourceUri") && lit.Kind == '"':
			sibling := strings.TrimSuffix(p, "/DataSourceUri") + "/Reading"
			r, ok := bd.at[sibling]
			id, sensed := b.of[Linked(b.bodies, lit.Text)+"#/Reading"]
			if !ok || r.Kind != '0' && r.Kind != '"' {
				continue
			}
			place := Place{Path: bd.path, Pointer: sibling, Surface: profile.Listed, Rule: SourceRule}
			switch {
			case sensed:
				place.Apart = !sameReading(b.qs[id].Value, r.Text)
				b.join(id, place)
			case strings.HasPrefix(bd.typ, "#ThermalMetrics.") && listedReading.MatchString(sibling):
				place.Rule = UnjoinedRule
				b.add(place, Gauge, r.Text)
			}
		}
	}
}

// states makes a quantity of each state a body names at its top, of a serial number shown wherever it is shown, and
// of each value a report definition's wildcard expands to.
func (b *builder) states(bd *body) {
	for _, p := range bd.pointers {
		lit := bd.at[p]
		if lit.Kind != '"' {
			continue
		}
		place := Place{Path: bd.path, Pointer: p}
		switch {
		case states[p]:
			place.Rule = StateRule
			b.add(place, Enum, lit.Text)
		case partSerial.MatchString(p) && parts[redfish.ResourceType(bd.typ)] && serial(unpadded(lit.Text)):
			place.Rule = IdentityRule
			b.serials[unpadded(lit.Text)] = append(b.serials[unpadded(lit.Text)], place)
		case strings.HasPrefix(bd.typ, "#MetricReportDefinition.") && wildcardValue.MatchString(p):
			place.Rule = WildcardRule
			b.add(place, Enum, lit.Text)
		}
	}
}

// identities makes a quantity of each serial number that names one part: shown by parts only, and never by two
// members of one collection, which are two parts however their serials read.
func (b *builder) identities() {
	for _, text := range slices.Sorted(maps.Keys(b.serials)) {
		places := b.serials[text]
		slices.SortFunc(places, byPlace)
		members := map[string]string{}
		one := true
		for _, p := range places {
			coll, member := collectionOf(p)
			if was, ok := members[coll]; ok && was != member {
				one = false
			}
			members[coll] = member
		}
		if !one {
			continue
		}
		id := b.add(places[0], Enum, text)
		for _, p := range places[1:] {
			b.join(id, p)
		}
	}
}

// collectionOf is the collection a serial's place lies in, and the member of it that holds the place: a resource's
// parent and the resource, or a legacy array and its member.
func collectionOf(p Place) (collection, member string) {
	if i := strings.LastIndexByte(p.Pointer, '/'); i > 0 {
		at := p.Pointer[:i]
		return p.Path + "#" + at[:strings.LastIndexByte(at, '/')], p.Path + "#" + at
	}
	return p.Path[:max(strings.LastIndexByte(p.Path, '/'), 0)], p.Path
}

// unpadded is s without the blanks that some places have at the ends of a number, as to a fixed width.
func unpadded(s string) string { return strings.Trim(s, " ") }

// serial says whether s can be a part's serial number and not a placeholder: four characters or more, a digit among
// them, and not one character repeated.
func serial(s string) bool {
	return len(s) >= 4 && strings.ContainsAny(s, "0123456789") && strings.Trim(s, s[:1]) != ""
}

// members joins each member a collection lists to the state of the resource it names, so it is listed while that
// is not Absent.
func (b *builder) members(bd *body) {
	for _, p := range bd.pointers {
		lit := bd.at[p]
		if !memberRef.MatchString(p) || lit.Kind != '"' {
			continue
		}
		if id, ok := b.of[Linked(b.bodies, lit.Text)+"#/Status/State"]; ok {
			b.join(id, Place{Path: bd.path, Pointer: strings.TrimSuffix(p, "/@odata.id"), Rule: MemberRule})
		}
	}
}

// Linked is the path held keeps what link names under: the link's own, else its other slash form, since a service
// answers both alike.
func Linked[V any](held map[string]V, link string) string {
	if _, ok := held[link]; ok {
		return link
	}
	bare := strings.TrimRight(link, "/")
	for _, path := range []string{bare, bare + "/"} {
		if _, ok := held[path]; ok {
			return path
		}
	}
	return link
}

// entries joins each report entry to the quantity at its property, or makes that property one.
func (b *builder) entries(bd *body) {
	if !strings.HasPrefix(bd.typ, "#MetricReport.") {
		return
	}
	for _, p := range bd.pointers {
		prop := bd.at[p]
		if !reportEntry.MatchString(p) || prop.Kind != '"' {
			continue
		}
		entry := strings.TrimSuffix(p, "/MetricProperty")
		value, stamp := bd.at[entry+"/MetricValue"], bd.at[entry+"/Timestamp"]
		path, pointer, ok := strings.Cut(prop.Text, "#")
		path = Linked(b.bodies, path)
		if value.Kind != '"' {
			continue
		}
		place := Place{Path: bd.path, Pointer: entry + "/MetricValue", Surface: profile.Report, Held: value.Text,
			Rule: PropertyRule}
		if stamp.Kind == '"' {
			place.At = stamp.Text
		}
		if !ok {
			if id, sensed := b.of[path+"#/Reading"]; sensed {
				b.join(id, place)
			}
			continue
		}
		if id, ok := b.of[path+"#"+pointer]; ok {
			b.join(id, place)
			continue
		}
		target, ok := b.bodies[path]
		if !ok {
			continue
		}
		if lit, ok := target.at[pointer]; ok {
			id := b.add(Place{Path: path, Pointer: pointer, Rule: TargetRule}, targetKind(pointer, lit), lit.Text)
			b.join(id, place)
		}
	}
}

// add makes the place a quantity of its own, unless it already shows one, and gives the quantity's ID.
func (b *builder) add(p Place, kind Kind, value string) string {
	id := p.Path + "#" + p.Pointer
	if q, ok := b.of[id]; ok {
		return q
	}
	b.qs[id] = &Quantity{Kind: kind, Value: value, Places: []Place{p}}
	b.of[id] = id
	return id
}

// sameReading says whether two captured readings are one value: plain decimals by what they are worth, however many
// zeros they carry, and any other text, an exponent's whose size is unbounded included, by its text.
func sameReading(a, b string) bool {
	plain := func(s string) bool { return platform.Decimal.MatchString(s) && !strings.ContainsAny(s, "eE") }
	if !plain(a) || !plain(b) {
		return a == b
	}
	x, _ := new(big.Rat).SetString(a)
	y, _ := new(big.Rat).SetString(b)
	return x.Cmp(y) == 0
}

// join adds the place to quantity id, unless it already shows one.
func (b *builder) join(id string, p Place) {
	key := p.Path + "#" + p.Pointer
	if _, ok := b.of[key]; ok {
		return
	}
	q := b.qs[id]
	q.Places = append(q.Places, p)
	b.of[key] = id
}

func legacyPattern(typ string) *regexp.Regexp {
	for prefix, re := range legacyReadings {
		if strings.HasPrefix(typ, prefix) {
			return re
		}
	}
	return nil
}

// chassis is the chassis path a resource sits under, or "" for one under none.
func chassis(path string) string {
	const under = "/redfish/v1/Chassis/"
	rest, ok := strings.CutPrefix(path, under)
	id, _, _ := strings.Cut(rest, "/")
	if !ok || id == "" {
		return ""
	}
	return under + id
}
