// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/internal/heard"
	"github.com/sineferro/roost/platform"
	rowform "github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/start/quantity"
)

// Why a series is held to no controller set.
var (
	ErrSet   = errors.New("characterize: the set is no controller set of a platform tree of the roost that loads")
	ErrNoSet = errors.New("characterize: no set of the roost has the signals and parts of the series, or more than one has: " +
		"name it with --set")
)

// Why a trouble is not held to what a roost states.
const (
	whyNoSignal = "the hardware file has no signal of the name"
	whyNoPart   = "the hardware file has no part of the name"
	whyAct      = "what the machine holds after the act is not known"
	whySwings   = "the sensor of the signal swings by itself"
)

// actRemove is the act of a trouble that pulls the part it is of.
const actRemove = "machine-remove"

// Against is s with each trouble held to the same one of another series.
func (s SeriesRead) Against(o SeriesRead) SeriesRead {
	s.Result = s.Result.Against(o.Result)
	return s
}

// HeldTo is s with each trouble that tells held to what a controller set, by its file in the roost, and its hardware file state.
// With no set it is the only one whose tree has all signals and parts of the series; where there is none, s is held to nothing.
func (s SeriesRead) HeldTo(req Request, set string) (SeriesRead, error) {
	h, err := s.holding(req, set)
	if errors.Is(err, ErrNoSet) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	defer h.p.o.close()
	s.To, s.Troubles = h.file, slices.Clone(s.Troubles)
	for i, t := range s.Troubles {
		s.Troubles[i].Held = h.held(t)
	}
	return s, nil
}

// holding is a series beside the controller set that it is held to.
type holding struct {
	s                      SeriesRead
	p                      *proposer // of the roost, with what the run has proposed
	file, tree, controller string
	family                 string // of the controller
	roles                  map[string]string
	hw                     *platform.Hardware
	set                    *platform.Set
	bound                  map[string]quantity.StatedRow // by the place that each binds over the series' first capture
	logs                   *platform.Teller              // of set
	bundles                []string                      // those of the tree that select the set
}

func (s SeriesRead) holding(req Request, set string) (h *holding, err error) {
	r, err := roostdir.Open(req.Roost)
	if err != nil {
		return nil, err
	}
	o := &opened{req: req, roost: r, shows: &shows{}}
	defer func() {
		if err != nil {
			o.close()
		}
	}()
	sets, err := setsNaming(r, "")
	if err != nil {
		return nil, err
	}
	var fits []*holding
	for _, c := range sets.lists {
		if set != "" && c.file != set {
			continue
		}
		p := &proposer{o: o, y: platform.Reader(), docs: map[string]*yaml.Node{}}
		h := &holding{s: s, p: p, file: c.file, tree: c.tree, controller: c.controller}
		if err := h.load(); err != nil || h.set == nil {
			if set != "" {
				return nil, ErrSet
			}
			continue
		}
		if set != "" || h.has() {
			fits = append(fits, h)
		}
	}
	switch {
	case set != "" && len(fits) == 0:
		return nil, ErrSet
	case len(fits) != 1:
		return nil, ErrNoSet
	}
	table, err := profile.Families(r.Families())
	if err != nil {
		return nil, err
	}
	fits[0].roles = table.Rules[fits[0].family].Roles
	return fits[0], nil
}

// load reads the tree as the run holds it.
func (h *holding) load() error {
	fsys, err := h.p.treeFS(h.tree)
	if err != nil {
		return err
	}
	pls, bundles, err := loaded(fsys)
	if err != nil {
		return err
	}
	id := h.controller + "/" + strings.TrimSuffix(path.Base(h.file), ".yaml")
	h.set, h.bundles = nil, nil
	for i, pl := range pls {
		if at := pl.Sets[h.controller]; at != nil && at.ID == id {
			h.hw, h.set, h.bundles = &pl.Hardware, at, append(h.bundles, bundles[i])
			h.family = pl.Topology.Controllers[h.controller].Family
		}
	}
	if h.set != nil {
		h.bound = quantity.Bindings(h.s.rs, h.set.Stated)
		h.logs = h.hw.Teller(&h.set.ControllerSet)
	}
	return nil
}

// loaded is a tree at each of its bundles.
func loaded(fsys fs.FS) ([]*platform.Platform, []string, error) {
	es, err := fs.ReadDir(fsys, "bundles")
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for _, e := range es {
		if name, ok := strings.CutSuffix(e.Name(), ".yaml"); ok && !strings.HasPrefix(name, ".") {
			names = append(names, name)
		}
	}
	pls, err := platform.LoadBundles(fsys, names)
	return pls, names, err
}

// has says whether the hardware has all that the troubles are of, and one of them is of something.
func (h *holding) has() bool {
	some := false
	for _, t := range h.s.Troubles {
		switch h.unheld(t) {
		case whyNoSignal, whyNoPart:
			return false
		case "":
			some = true
		}
	}
	return some
}

// unheld is why what the machine makes of t cannot be told, "" where it can.
func (h *holding) unheld(t heard.Trouble) string {
	_, signal := h.hw.Signals[t.Signal]
	_, part := h.hw.Components[t.Of]
	switch {
	case t.Signal != "" && !signal:
		return whyNoSignal
	case t.Signal != "":
		return ""
	case t.Steps[0].Act != actRemove:
		return whyAct
	case !part:
		return whyNoPart
	}
	return ""
}

// turn is a change of the machine in a round of a trouble. Was is what a key that is always there held before.
type turn struct {
	step int
	platform.LogChange
	was string
}

// stand is what the machine holds after a step: the limits that are passed, and the faults.
type stand map[statekey.Key]string

// round is what the machine makes of round r of t: what it holds before the first step and after each, and how it changes.
func (h *holding) round(t heard.Trouble, r int) (stands []stand, turns []turn) {
	last := len(t.Steps)
	if t.Signal == "" {
		k := statekey.Faulted(t.Of, statekey.FaultAbsent)
		stands = []stand{{}}
		for range last - 1 {
			stands = append(stands, stand{k: ""})
		}
		return h.rated(append(stands, stand{}), []turn{{step: 1, LogChange: platform.LogChange{Key: k}},
			{step: last, LogChange: platform.LogChange{Key: k, Gone: true}}})
	}
	rule, _ := h.hw.LimitsOf(t.Signal)
	limits := rule.Stated()
	now := stand{}
	for step := range last + 1 {
		at := (step + last - 1) % last // what the last step gives back is there before the first
		value := t.Steps[at].Values[r]
		v, _, _ := signal.Number(value)
		next := maps.Clone(now)
		for _, l := range limits {
			k := statekey.Limit(t.Signal, l.Limit)
			number, ok := h.number(t.Signal, l)
			if !ok {
				continue
			}
			_, stood := now[k]
			passed := platform.Passed(l.Limit, v, number, rule.Hysteresis.Value(), stood)
			c := platform.LogChange{Key: k, Gone: stood, Text: value, Limit: plainNumber(number)}
			switch {
			case passed && !stood:
				next[k] = value
				turns = append(turns, turn{step: step, LogChange: c})
			case !passed && stood:
				delete(next, k)
				turns = append(turns, turn{step: step, LogChange: c})
			}
		}
		stands, now = append(stands, next), next
	}
	turns = slices.DeleteFunc(turns, func(t turn) bool { return t.step == 0 })
	return h.rated(stands, turns)
}

// number is the number of a limit: that of the hardware file, or that of the capture where it says so.
func (h *holding) number(id string, l platform.StatedLimit) (int64, bool) {
	if !l.Number.Captured() {
		return l.Number.Value(), true
	}
	for _, r := range h.bound {
		if r.Source == quantity.SourceOf(statekey.LimitNumber(id, l.Limit)) {
			v, _, ok := signal.Number(r.Captured.Text)
			return v, ok
		}
	}
	return 0, false
}

// plainNumber is a number of millionths as a file has it.
func plainNumber(v int64) string { return strconv.FormatFloat(float64(v)/signal.Unit, 'f', -1, 64) }

// rated adds the changes of healths to turns.
func (h *holding) rated(stands []stand, turns []turn) ([]stand, []turn) {
	for step := 1; step < len(stands); step++ {
		for _, owner := range h.hw.Rated() {
			was, is := h.health(stands[step-1], owner), h.health(stands[step], owner)
			if was != is {
				turns = append(turns, turn{step: step, was: was,
					LogChange: platform.LogChange{Key: statekey.Region(owner, statekey.HealthRegion), Text: is}})
			}
		}
	}
	return stands, turns
}

func worse(a, b string) string {
	return statekey.Healths[max(slices.Index(statekey.Healths, a), slices.Index(statekey.Healths, b), 0)]
}

// health is that of a part or a computer, by the alarms of the hardware.
func (h *holding) health(s stand, owner string) string {
	is := statekey.HealthOK
	for _, a := range h.hw.Alarms {
		for k, text := range s {
			if a.On() && a.Holds(text) && a.Worsens(k) == owner {
				is = worse(is, a.Health.Is)
			}
		}
	}
	return is
}

// rollup is the worst health of a part or a computer and what it carries that is there, or of the whole machine.
func (h *holding) rollup(s stand, owner string) string {
	is := statekey.HealthOK
	for _, of := range h.hw.Rated() {
		_, out := s[statekey.Faulted(of, statekey.FaultAbsent)]
		if !out && h.carries(owner, of) {
			is = worse(is, h.health(s, of))
		}
	}
	return is
}

// carries says whether the rollup of owner counts the health of of.
func (h *holding) carries(owner, of string) bool { return slices.Contains(h.hw.RolledUp(of), owner) }

// shown is what the row of a source of health shows, and whether the source is one that a trouble of t's kind is told by.
func (h *holding) shown(s stand, source quantity.Source, t heard.Trouble) (word string, ok bool) {
	if id, limited := rowform.LimitedSignal(string(source)); limited {
		word = statekey.HealthOK
		for k := range s {
			if k.Class() == statekey.LimitKey && k.Owner() == id {
				word = worse(word, statekey.LimitHealth(k.Name()))
			}
		}
		return word, true
	}
	k, _ := source.Key()
	switch {
	case k.Class() != statekey.RegionKey:
	case k.Name() == statekey.HealthRegion:
		return h.health(s, k.Owner()), true
	case k.Name() == statekey.HealthRollup:
		return h.rollup(s, k.Owner()), true
	}
	return "", false
}

// told is an entry that a log of the set appends at a step, as each round has it: by the alarm that has it do so, and by the name
// of the entry, or that of the alarm where a message of DMTF stands in.
type told struct {
	step             int
	log, alarm, name string
	stands           bool
	key              statekey.Key
	gone             bool
	rounds           []platform.LogEntry
}

// entriesAt is the path of the entries of a log.
func (h *holding) entriesAt(log string) string {
	return strings.TrimSuffix(h.resolved(h.set.Capabilities.EventLog.Logs[log].Service), "/") + entriesOf
}

const entriesOf = "/Entries"

// resolved is a path of the set with the resource of the role that it may start at.
func (h *holding) resolved(at string) string {
	return rowform.Fill(at, map[string]string{"system": h.roles["system"], "manager": h.roles["manager"]})
}

// takes are the entries that the logs append at a change.
func (h *holding) takes(c turn) []told {
	var out []told
	for _, name := range slices.Sorted(maps.Keys(h.hw.Alarms)) {
		a, at := h.hw.Alarms[name], c.LogChange
		if c.was != "" {
			at.Gone = !a.Holds(c.Text)
		}
		if !a.On() || at.Gone && !a.Holds(c.was) {
			continue
		}
		for _, l := range a.Log {
			e, ok := h.logs.Told(a, l, at)
			if !ok {
				continue
			}
			e.Origin = h.resolved(e.Origin)
			of := told{step: c.step, log: l.In, alarm: name, name: l.Entry, stands: l.StandsIn(), key: c.Key, gone: at.Gone,
				rounds: []platform.LogEntry{e}}
			if at.Gone {
				of.name = l.Clear
			}
			if of.stands {
				of.name = name
			}
			out = append(out, of)
		}
	}
	return out
}

// tells are the entries that the logs append in every round of t.
func (h *holding) tells(t heard.Trouble) []told {
	var out []told
	for r := range t.Rounds {
		_, turns := h.round(t, r)
		var here []told
		for _, c := range turns {
			here = append(here, h.takes(c)...)
		}
		if r == 0 {
			out = here
			continue
		}
		var both []told
		for _, a := range out {
			if i := slices.IndexFunc(here, func(b told) bool {
				return a.step == b.step && a.log == b.log && a.alarm == b.alarm && a.name == b.name && a.key == b.key &&
					a.gone == b.gone
			}); i >= 0 {
				a.rounds = append(a.rounds, here[i].rounds...)
				both = append(both, a)
			}
		}
		out = both
	}
	return out
}

// held compares t to what the set and the hardware state.
func (h *holding) held(t heard.Trouble) []heard.Finding {
	if t.Verdict == heard.Void {
		return nil
	}
	if why := cmp.Or(h.unheld(t), h.swings(t)); why != "" {
		return []heard.Finding{{Class: heard.Unheld, Why: why}}
	}
	out := h.heldLimits(t)
	out = append(out, heard.Compare(t.Entries, h.tells(t), func(e heard.Heard) (int, string) { return e.Step, e.Log },
		func(e told) (int, string) { return e.step, h.entriesAt(e.log) }, func(a heard.Heard, b told) bool {
			return same(t, a,
				b.rounds)
		})...)
	out = append(out, h.heldChanges(t)...)
	if len(out) == 0 {
		return []heard.Finding{{Class: heard.Nothing}}
	}
	return out
}

// swings is why nothing can be told of a signal whose sensor the series holds for noise.
func (h *holding) swings(t heard.Trouble) string {
	for _, at := range h.sensorsOf(t.Signal) {
		if slices.Contains(h.s.Swinging(t), at) {
			return whySwings
		}
	}
	return ""
}

// sensorsOf are the sensors whose readings the rows say are the signal's.
func (h *holding) sensorsOf(id string) []string {
	var out []string
	for _, at := range slices.Sorted(maps.Keys(h.s.calm.Sensors)) {
		if r, ok := h.bound[h.s.calm.Sensors[at].Reads]; ok && id != "" && r.Source == quantity.SourceOf(statekey.Quantity(id)) {
			out = append(out, at)
		}
	}
	return out
}

// shows is the number that the first of the sensors that followed t to publish a limit has for it, and where.
func (h *holding) shows(t heard.Trouble, limit string) (number int64, at string, ok bool) {
	for _, f := range t.Followed {
		if v, ok := f.Limits[limit]; ok {
			return heard.Micro(v), h.s.calm.Sensors[f.At].Shows[limit], true
		}
	}
	return 0, "", false
}

// place is where a limit of t is shown, or the reading where it is nowhere.
func (h *holding) place(t heard.Trouble, limit string) string {
	_, at, _ := h.shows(t, limit)
	return cmp.Or(at, h.s.calm.Sensors[t.Followed[0].At].Reads)
}

// heldLimits compares the sensors that followed a signal, and the limits that it was told to pass.
func (h *holding) heldLimits(t heard.Trouble) []heard.Finding {
	if t.Signal == "" {
		return nil
	}
	var out []heard.Finding
	add := func(c heard.Class, at string) { out = append(out, heard.Finding{Class: c, At: at}) }
	stated := h.sensorsOf(t.Signal)
	for _, f := range t.Followed {
		at := h.s.calm.Sensors[f.At].Reads
		_, bound := h.bound[at]
		switch {
		case slices.Contains(stated, f.At):
			add(heard.Alike, at)
		case bound:
			add(heard.Otherwise, at)
		default:
			add(heard.Unstated, at)
		}
	}
	for _, at := range stated {
		if !slices.ContainsFunc(t.Followed, func(f heard.Reading) bool { return f.At == at }) {
			add(heard.Unheard, h.s.calm.Sensors[at].Reads)
		}
	}
	rule, _ := h.hw.LimitsOf(t.Signal)
	passings, _ := t.Passings()
	for _, p := range passings {
		class := heard.Unstated
		if n := rule.Number(p.Limit); n != (platform.LimitNumber{}) {
			class = heard.Alike
			if v, ok := h.number(t.Signal, platform.StatedLimit{Limit: p.Limit, Number: n}); !ok || !p.Fits(v) {
				class = heard.Otherwise
			}
		}
		add(class, h.place(t, p.Limit))
	}
	for _, l := range h.otherNumbers(t, passings) {
		add(heard.Otherwise, h.place(t, l))
	}
	return out
}

// otherNumbers are the limits whose number the sensor gives otherwise than the hardware file, though the series passed none.
func (h *holding) otherNumbers(t heard.Trouble, passings []heard.Passing) []string {
	rule, _ := h.hw.LimitsOf(t.Signal)
	var out []string
	for _, l := range rule.Stated() {
		shows, _, ok := h.shows(t, l.Limit)
		if ok && !l.Number.Captured() && shows != l.Number.Value() &&
			!slices.ContainsFunc(passings, func(p heard.Passing) bool { return p.Limit == l.Limit }) {
			out = append(out, l.Limit)
		}
	}
	return out
}

// change is a health that the roost has a place show from a step on.
type change struct {
	step     int
	at, text string
}

// heldChanges compares what changed to the healths that the rows of the set show. A change at a place whose row shows anything
// else is not held.
func (h *holding) heldChanges(t heard.Trouble) []heard.Finding {
	stands, _ := h.round(t, 0)
	var shows []change
	for _, at := range slices.Sorted(maps.Keys(h.bound)) {
		r := h.bound[at]
		row := h.set.Stated[r.Index]
		for step := 1; step < len(stands); step++ {
			was, ok := h.shown(stands[step-1], r.Source, t)
			if is, _ := h.shown(stands[step], r.Source, t); ok && was != is {
				shows = append(shows, change{step, at, row.Text(is)})
			}
		}
	}
	var said []heard.Changed
	var out []heard.Finding
	for _, c := range t.Changes {
		if r, bound := h.bound[c.At]; bound {
			if _, ok := h.shown(stands[0], r.Source, t); !ok {
				out = append(out, heard.Finding{Class: heard.Unheld, Step: c.Step, At: c.At})
				continue
			}
		}
		said = append(said, c)
	}
	return append(heard.Compare(said, shows, func(c heard.Changed) (int, string) { return c.Step, c.At },
		func(c change) (int, string) { return c.step, c.at }, func(a heard.Changed, b change) bool { return a.Is == b.text }),
		out...)
}

// named is a number of an entry's text that a series gave a name. A text may ask for more decimals than there is room for.
var named = regexp.MustCompile(`\{(\?|value|(?:lower|upper)-[a-z]+)(?::([0-9]{1,3}))?\}`)

// writtenIn is a text of an entry as the BMC wrote it in round r of t. A number that no name was found for is a zero byte.
func writtenIn(t heard.Trouble, e heard.Heard, text string, r int) string {
	return named.ReplaceAllStringFunc(text, func(at string) string {
		m := named.FindStringSubmatch(at)
		decimals, _ := strconv.Atoi(m[2])
		switch m[1] {
		case "?":
			return "\x00"
		case "value":
			v, _ := strconv.ParseFloat(t.Steps[e.Step-1].Values[r], 64)
			return strconv.FormatFloat(v, 'f', decimals, 64)
		}
		for _, f := range t.Followed {
			if v, ok := f.Limits[m[1]]; ok {
				return strconv.FormatFloat(v, 'f', decimals, 64)
			}
		}
		return at
	})
}

// anyNumber stands for a number that the series gives another each time.
const anyNumber = `[-+]?[0-9]+(\.[0-9]+)?`

// same says whether what a log appends in each round is what the BMC said.
func same(t heard.Trouble, e heard.Heard, rounds []platform.LogEntry) bool {
	for r, s := range rounds {
		if e.Type != "" && e.Type != s.EntryType || e.Severity != s.Severity || e.MessageID != s.MessageID ||
			strings.TrimSuffix(e.Origin, "/") != strings.TrimSuffix(s.Origin, "/") || len(e.Args) != len(s.MessageArgs) {
			return false
		}
		stated := append([]string{s.Message}, s.MessageArgs...)
		for i, text := range append([]string{e.Message}, e.Args...) {
			said := writtenIn(t, e, text, r)
			if strings.Contains(said, "\x00") {
				fits, err := regexp.MatchString("^"+strings.ReplaceAll(regexp.QuoteMeta(said), "\x00", anyNumber)+"$", stated[i])
				if err != nil || !fits {
					return false
				}
			} else if said != stated[i] {
				return false
			}
		}
	}
	return true
}
