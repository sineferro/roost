// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/statekey"
)

// Alarm is what a machine tells while it holds what When says: one alarm for each key that fits, which each stands by itself. It
// has one effect at least. What it is told in is a controller's own, which the alarm names by the log and the entry, or by the
// place of a property; a controller, or a level of its firmware, that has no such log, entry or place tells nothing of it.
type Alarm struct {
	When AlarmCause `yaml:"when" json:"when"`
	// For is how long the cause has to stand, by the node's clock, before the alarm does; at once where not given. What the
	// machine starts with has stood for long.
	For Span `yaml:"for,omitempty" json:"for,omitzero"`
	// Health has the health of a part or a computer be no better than it says.
	Health *AlarmHealth `yaml:"health,omitempty" json:"health,omitempty"`
	// Log are the logs that say that the alarm stands, and that it is over, at most 8. An empty list says that none does.
	Log []AlarmLog `yaml:"log,omitempty" json:"log,omitzero"`
	// Set are the properties that show another value while the alarm stands, at most 16.
	Set []AlarmSet `yaml:"set,omitempty" json:"set,omitempty"`
	// Enabled is false for an alarm that tells nothing until an operator turns it on.
	Enabled *bool `yaml:"enabled,omitempty" json:"enabled,omitempty"`
}

// On says whether a is on, as it is unless it says otherwise.
func (a Alarm) On() bool { return a.Enabled == nil || *a.Enabled }

// AlarmCause is what an alarm waits for: a limit that is passed, or a key of the machine. One of Past and Key is given. Both may
// have holes: `{i}` for a number, and `{name*}` for any characters without a dot.
type AlarmCause struct {
	// Past is a limit of a signal, as `gpu{i}.temp0.upper-critical`.
	Past string `yaml:"past,omitempty" json:"past,omitempty"`
	// Key is a key of the machine, as `f:psu{n}.absent`.
	Key string `yaml:"key,omitempty" json:"key,omitempty"`
	// Is is the value that Key has to have. Without one the alarm stands while the machine holds the key, and is told anew as its
	// value changes.
	Is string `yaml:"is,omitempty" json:"is,omitempty"`
}

// AlarmHealth is a health that an alarm gives.
type AlarmHealth struct {
	// Of is a part or a computer, which may have the holes of the cause, by their names alone.
	Of string `yaml:"of" json:"of"`
	// Is is `warning` or `critical`. The health is the worst of what the alarms give and what the operator gave.
	Is string `yaml:"is" json:"is"`
}

// AlarmLog is a log that tells of an alarm. Where it names no entry, a standard message of DMTF stands in for the words of a
// firmware that nobody recorded: that of the limit, or, where there is none or its signal has no unit, that of the health which
// the alarm gives.
type AlarmLog struct {
	// In is the name of a log of `event-log`, in the set of each controller that has one of the name.
	In string `yaml:"in" json:"in"`
	// Entry is the entry of the log that tells that the alarm stands.
	Entry string `yaml:"entry,omitempty" json:"entry,omitempty"`
	// Clear is the entry that tells that it is over. A limit whose signal has no reading any more is not over.
	Clear string `yaml:"clear,omitempty" json:"clear,omitempty"`
	// Standing has the log tell of the alarm also as the controller comes up while it stands, as firmware does that looks at its
	// sensors afresh; the node's own start appends nothing.
	Standing bool `yaml:"standing,omitempty" json:"standing,omitempty"`
}

// StandsIn says whether a message of DMTF stands in for what the log says.
func (l AlarmLog) StandsIn() bool { return l.Entry == "" && l.Clear == "" }

// AlarmSet is a property that shows a value while an alarm stands.
type AlarmSet struct {
	// At is the place, `<path>#<pointer>`, as in a stated row, with the holes of the cause by their names alone and no selector.
	// The capture has a value there, and no stated row binds it.
	At string `yaml:"at" json:"at"`
	// To is the value, of the captured one's type.
	To AlarmValue `yaml:"to" json:"to"`
}

// AlarmValue is a text, a number or a boolean, as JSON writes it.
type AlarmValue struct{ json.RawMessage }

// UnmarshalYAML reads an AlarmValue.
func (v *AlarmValue) UnmarshalYAML(n *yaml.Node) error {
	v.RawMessage = json.RawMessage(n.Value)
	if n.Tag == "!!str" {
		v.RawMessage, _ = json.Marshal(n.Value) // a text
	}
	if n.Kind != yaml.ScalarNode || !v.plain() {
		return errAlarmValue
	}
	return nil
}

var errAlarmValue = errors.New("a value that is no text, number or boolean, as JSON writes them")

// Span is a time, written as 30s.
type Span time.Duration

// String is s as it is written.
func (s Span) String() string { return time.Duration(s).String() }

// MarshalText writes s.
func (s Span) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText reads s.
func (s *Span) UnmarshalText(text []byte) error {
	d, err := time.ParseDuration(string(text))
	if err != nil {
		return errSpan
	}
	*s = Span(d)
	return nil
}

var errSpan = errors.New("a time that is not written as 30s")

// The bounds on alarms: how long one waits, how many a machine has, how many keys one fits, and of one the logs, the properties
// and the bytes of each text.
const (
	MaxAlarmFor  = maxTiming
	MaxAlarms    = 256
	MaxAlarmFits = 1024
	maxAlarmLogs = 8
	maxAlarmSets = 16
	maxAlarmText = 512
)

// alarmActs are what a node's operator API has beside its alarms, at the path where it has each by its name.
var alarmActs = []string{"set", "clear", "enable"}

// IsAlarmName says whether an alarm may have the name.
func IsAlarmName(name string) bool {
	return IsName(name) && len(name) <= maxCapValue && !slices.Contains(alarmActs, name)
}

// Pattern is the key that a waits for, with its holes.
func (a Alarm) Pattern() string {
	if a.When.Past != "" {
		return binding.LimitPrefix + a.When.Past
	}
	return a.When.Key
}

// OfLimit says whether a waits for a limit.
func (a Alarm) OfLimit() bool { return strings.HasPrefix(a.Pattern(), binding.LimitPrefix) }

// Holds says whether text is one at which a stands, while the machine holds a key that a fits.
func (a Alarm) Holds(text string) bool { return a.When.Is == "" || a.When.Is == text }

// Fits binds the holes of a to what stands for them in k, or says that a does not wait for k.
func (a Alarm) Fits(k statekey.Key) (map[string]string, bool) {
	return binding.Match(a.Pattern(), k.String())
}

// Worsens is the part or computer whose health a worsens where it stands by k, "" for none.
func (a Alarm) Worsens(k statekey.Key) string {
	bound, fits := a.Fits(k)
	if a.Health == nil || !fits {
		return ""
	}
	return binding.Fill(a.Health.Of, bound)
}

// Rated are the parts and computers whose health an alarm of h may worsen, sorted. Each holds its operator's health at
// statekey.Condition, beside the one that it shows.
func (h *Hardware) Rated() []string {
	rated := map[string]bool{}
	for _, a := range h.Alarms {
		for _, owner := range h.Worsened(a) {
			rated[owner] = true
		}
	}
	return slices.Sorted(maps.Keys(rated))
}

// RolledUp are the owners whose rollup counts the health of owner: itself, what carries it, the computers that it or one of
// those is charted below, and the node.
func (h *Hardware) RolledUp(owner string) []string {
	out := []string{statekey.Unit}
	add := func(id string) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for at := owner; at != "" && !slices.Contains(out, at); at = h.Components[at].Board {
		add(at)
		for up := h.Statechart[at].Parent; up != ""; up = h.Statechart[up].Parent {
			if _, computer := h.Computers[up]; computer {
				add(up)
			}
		}
	}
	return out
}

func (h *Hardware) isRated(owner string) bool {
	for _, a := range h.Alarms {
		if slices.Contains(h.Worsened(a), owner) {
			return true
		}
	}
	return false
}

// rates says whether an alarm of h gives a health, without which there is no rollup.
func (h *Hardware) rates() bool {
	for _, a := range h.Alarms {
		if a.Health != nil {
			return true
		}
	}
	return false
}

// Worsened are the parts and computers that the machine may come to worsen the health of by a.
func (h *Hardware) Worsened(a Alarm) []string {
	if a.Health == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range h.held(a, slices.DeleteFunc(h.fits(a.Pattern()), IsHealth)) { // whether a health is there is asked by this
		owner := a.Worsens(k)
		if _, computer := h.Computers[owner]; (computer || h.has(owner)) && !seen[owner] {
			seen[owner] = true
			out = append(out, owner)
		}
	}
	return out
}

// healths are the regions that hold a health.
var healths = []string{statekey.HealthRegion, statekey.KeptHealth, statekey.Condition, statekey.HealthRollup}

// IsHealth says whether k holds a health, which is caused, and is no cause of one.
func IsHealth(k statekey.Key) bool {
	return k.Class() == statekey.RegionKey && slices.Contains(healths, k.Name())
}

// Causes are the keys that a waits for and that the machine may come to hold, with the text that a asks for. A port, a slot or a
// setting that no hardware file names has a made-up name in them. They are sorted.
func (h *Hardware) Causes(a Alarm) []statekey.Key {
	keys := h.held(a, h.fits(a.Pattern()))
	slices.Sort(keys)
	return slices.Compact(keys)
}

// held are those of keys that the machine may come to hold with the text that a asks for.
func (h *Hardware) held(a Alarm, keys []statekey.Key) []statekey.Key {
	return slices.DeleteFunc(keys, func(k statekey.Key) bool {
		switch k.Class() {
		case statekey.LimitKey, statekey.CableKey, statekey.LinkDownKey, statekey.MediaKey, statekey.StagedKey,
			statekey.SettingKey:
			return false
		case statekey.QuantityKey, statekey.InputKey:
			return true
		}
		if a.When.Is == "" {
			return !h.mirrors(k)
		}
		return h.holds(k, a.When.Is) != nil
	})
}

// OfHealth says whether a may wait for a health. Which of those a machine holds goes by what all of its alarms are, so that the
// Causes of a do as well. Those of any other alarm, and what one has Worsened, go by nothing but the alarm and the hardware.
func (a Alarm) OfHealth() bool {
	owner, word, _ := strings.Cut(a.Pattern(), ".")
	return !strings.Contains(owner, ":") && slices.ContainsFunc(healths, func(health string) bool {
		_, fits := binding.Match(word, health)
		return fits
	})
}

// comesAndGoes says whether a key is there only while what it says is so, and not with one text or another all the time.
func comesAndGoes(k statekey.Key) bool {
	switch k.Class() {
	case statekey.LimitKey, statekey.FaultKey, statekey.CableKey, statekey.LinkDownKey, statekey.MediaKey, statekey.StagedKey,
		statekey.SettingKey:
		return true
	}
	return false
}

// checkAlarms holds the alarms to their forms, and each to a cause and a health's owner that the hardware has.
func (h *Hardware) checkAlarms() error {
	return refusedBy(hardwareFile, cmp.Or(refuse(len(h.Alarms) > MaxAlarms, "/alarms", "more than 256 alarms"),
		fault.Values("alarms", h.Alarms, h.CheckAlarm)))
}

// CheckAlarm refuses an alarm that no machine of h can have, at the place in it, whatever its controllers tell.
func (h *Hardware) CheckAlarm(name string, a Alarm) error {
	if err := a.checkAs(name); err != nil { // before its pattern is read
		return err
	}
	return h.CheckReach(name, a, h.Causes(a), h.Worsened(a))
}

// checkAs holds a to its form, and to a name that an alarm may have.
func (a Alarm) checkAs(name string) error {
	return cmp.Or(refuse(!IsName(name) || len(name) > maxCapValue, "", noID), refuse(!IsAlarmName(name), "",
		"a name that a node has for an act on its alarms: set, clear or enable"), a.check())
}

// CheckReach is CheckAlarm for one who has the Causes of a and what it has Worsened already.
func (h *Hardware) CheckReach(name string, a Alarm, causes []statekey.Key, worsened []string) error {
	if err := a.checkAs(name); err != nil {
		return err
	}
	if len(causes) == 0 {
		return h.never(a)
	}
	at := "/when/key"
	if a.When.Past != "" {
		at = "/when/past"
	}
	always := a.When.Is == "" && slices.ContainsFunc(causes, func(k statekey.Key) bool { return !comesAndGoes(k) })
	ends := a.Health != nil || len(a.Set) > 0 || a.For != 0 ||
		slices.ContainsFunc(a.Log, func(l AlarmLog) bool { return l.Clear != "" || l.StandsIn() })
	if err := cmp.Or(refuse(len(causes) > MaxAlarmFits, at, "a key that fits more than 1024 of the machine"),
		refuse(always && ends, "/when/is", "left out of a key that the machine holds at all times, so that the alarm never ends"),
		refuse(a.Health != nil && slices.ContainsFunc(causes, IsHealth), at, "a health, which is caused and causes none"),
	); err != nil {
		return err
	}
	if a.Health != nil && len(worsened) == 0 {
		return &fault.Error{Kind: ErrReference, At: "/health/of", Why: "no part or computer of the hardware"}
	}
	return nil
}

// never refuses an alarm that waits for what the machine never comes to.
func (h *Hardware) never(a Alarm) error {
	never := func(at, why string) error { return &fault.Error{Kind: ErrReference, At: at, Why: why} }
	fits, any := h.fits(a.Pattern()), a
	any.When.Is = ""
	switch {
	case a.When.Past != "":
		return never("/when/past", "a limit that no rule gives")
	case len(h.held(any, slices.Clone(fits))) > 0:
		return never("/when/is", "a text that the key never has")
	case slices.ContainsFunc(fits, func(k statekey.Key) bool {
		return k.Class() == statekey.QuantityKey || k.Class() == statekey.InputKey
	}):
		return never("/when/key", "a reading, which a limit judges")
	}
	return never("/when/key", "a key that the machine never holds")
}

// Text is a as a machine holds it, one line of JSON that says whether it is on.
func (a Alarm) Text() string {
	a.Enabled = new(a.On())
	text, _ := json.Marshal(a)
	return string(text)
}

// AlarmRefusal is where in an alarm the refusal err of CheckAlarm or CheckAlarmLogs is, as a JSON pointer, and why, in words that
// quote nothing of the alarm.
func AlarmRefusal(err error) (at, why string) {
	e, ok := errors.AsType[*fault.Error](err)
	if !ok {
		return "", err.Error()
	}
	return e.At, e.Why
}

// check holds a to its form.
func (a Alarm) check() error {
	w, at := a.When, "/when/key"
	if w.Past != "" {
		at = "/when/past"
		if _, _, ok := statekey.CutLimit(w.Past); !ok {
			return refuse(true, at, "no limit of a signal, as gpu1.temp0.upper-critical")
		}
	}
	if err := cmp.Or(refuse((w.Past == "") == (w.Key == ""), "/when", "not one of past and key"),
		refuse(len(a.Pattern()) > maxAlarmText, at, "over 512 bytes")); err != nil {
		return err
	}
	holes, err := binding.Holes(a.Pattern())
	if err != nil {
		return refuse(true, at, "a key that "+err.Error())
	}
	if err := cmp.Or(refuse(w.Is != "" && a.OfLimit(), "/when/is",
		"a text of a limit's key, which is the reading that passed it"),
		refuse(len(w.Is) > maxAlarmText, "/when/is", "over 512 bytes"),
		refuse(a.For < 0 || time.Duration(a.For) > MaxAlarmFor, "/for", "outside 0s to 24h"),
		refuse(a.Health == nil && a.Log == nil && len(a.Set) == 0, "", "no effect: health, log or set"),
		refuse(len(a.Log) > maxAlarmLogs, "/log", "more than 8 items"),
		refuse(len(a.Set) > maxAlarmSets, "/set", "more than 16 items")); err != nil {
		return err
	}
	filled := func(at, text string) error {
		names, err := binding.Placeholders(text)
		if err != nil {
			return refuse(true, at, "a hole that is not written by its name alone, as {part}")
		}
		return refuse(slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(holes, n) }), at,
			"a hole that the key of when does not have")
	}
	if a.Health != nil {
		if err := cmp.Or(refuse(len(a.Health.Of) > maxAlarmText, "/health/of", "over 512 bytes"), filled("/health/of",
			a.Health.Of),
			word("/health/is", a.Health.Is, []string{statekey.HealthWarning, statekey.HealthCritical})); err != nil {
			return err
		}
	}
	places, tells := map[string]bool{}, map[AlarmLog]bool{}
	err = cmp.Or(fault.Each("log", a.Log, func(l AlarmLog) error {
		named := func(name string) bool { return name == "" || IsName(name) && len(name) <= maxCapValue }
		same := AlarmLog{In: l.In, Entry: l.Entry, Clear: l.Clear}
		twice := tells[same]
		tells[same] = true
		return cmp.Or(refuse(l.In == "" || !named(l.In), "/in", noID), refuse(!named(l.Entry), "/entry", noID),
			refuse(!named(l.Clear), "/clear", noID), refuse(twice, "", "given twice"),
			refuse(l.Standing && l.Entry == "" && l.Clear != "", "/standing", "given beside no entry"))
	}), fault.Each("set", a.Set, func(s AlarmSet) error {
		path, pointer, cut := strings.Cut(s.At, "#")
		if !cut {
			return refuse(true, "/at", "not written <path>#<pointer>")
		}
		is := strings.TrimSuffix(path, "/") + "#" + pointer // a service answers a path with a slash at its end as without
		twice := places[is]
		places[is] = true
		place, err := binding.ParsePlace(s.At)
		if err != nil {
			return refuse(true, "/at", "a place that "+err.Error())
		}
		selects := slices.ContainsFunc(place.Pointer, func(s binding.Segment) bool { return s.Selector })
		return cmp.Or(refuse(len(s.At) > maxAlarmText, "/at", "over 512 bytes"), refuse(twice, "/at", "the place of another"),
			refuse(selects, "/at", "a selector, which only a stated row has"), filled("/at", s.At),
			refuse(len(s.To.RawMessage) == 0, "/to", "left out or null, where a text, a number, true or false goes"),
			refuse(len(s.To.RawMessage) > maxAlarmText, "/to", "over 512 bytes"),
			refuse(!s.To.plain(), "/to", errAlarmValue.Error()))
	}))
	if err != nil {
		return err
	}
	a.Enabled = new(false) // by which it is longest
	return refuse(len(a.Text()) > statekey.MaxText, "", "over 4096 bytes in all, as JSON")
}

// plain says whether v is no object, no list and no null.
func (v AlarmValue) plain() bool {
	return json.Valid(v.RawMessage) && !strings.ContainsAny(string(v.RawMessage[:1]), "{[n \t\r\n")
}

// Place is where s shows its value for the key k, by which a stands: a path and a pointer.
func (s AlarmSet) Place(a Alarm, k statekey.Key) (path, pointer string) {
	bound, _ := a.Fits(k)
	path, pointer, _ = strings.Cut(binding.Fill(s.At, bound), "#")
	return path, pointer
}

// CheckAlarmLogs refuses an alarm that names a log, or an entry of one, that none of the sets has, or an entry that is written of
// what the alarm does not know.
func (h *Hardware) CheckAlarmLogs(a Alarm, sets ...*ControllerSet) error {
	return h.checkAlarmLogs(a, h.tellers(sets))
}

func (h *Hardware) tellers(sets []*ControllerSet) []*Teller {
	out := make([]*Teller, len(sets))
	for i, s := range sets {
		out[i] = h.Teller(s)
	}
	return out
}

func (h *Hardware) checkAlarmLogs(a Alarm, sets []*Teller) error {
	for _, s := range sets {
		if err := s.checkTold(a); err != nil {
			return err
		}
	}
	return fault.Each("log", a.Log, func(l AlarmLog) error {
		logged := slices.DeleteFunc(slices.Clone(sets), func(s *Teller) bool { _, has := s.log(l.In); return !has })
		if len(logged) == 0 {
			return &fault.Error{Kind: ErrReference, At: "/in", Why: "a log that no controller has"}
		}
		lacks := func(at, name string) error {
			if name == "" || slices.ContainsFunc(logged, func(s *Teller) bool {
				m, _ := s.log(l.In)
				_, has := m.Entries[name]
				return has
			}) {
				return nil
			}
			return &fault.Error{Kind: ErrReference, At: at, Why: "an entry that no log of the name has"}
		}
		return cmp.Or(lacks("/entry", l.Entry), lacks("/clear", l.Clear))
	})
}

// log is the log of s by its name, and whether s has it.
func (s *ControllerSet) log(name string) (LogModel, bool) {
	if s.Capabilities.EventLog == nil {
		return LogModel{}, false
	}
	m, has := s.Capabilities.EventLog.Logs[name]
	return m, has
}

// checkTold holds what s has of the entries that a names to texts that a fills, and to sensors that s has.
func (s *Teller) checkTold(a Alarm) error {
	holes, _ := binding.Holes(a.Pattern())
	return fault.Each("log", a.Log, func(l AlarmLog) error {
		m, has := s.log(l.In)
		if !has {
			return nil
		}
		if l.StandsIn() {
			for _, k := range s.h.Causes(a) {
				if _, err := s.standIn(a, l.In, LogChange{Key: k}); err != nil {
					return err
				}
			}
			return nil
		}
		told := func(at, name string, gone bool) error {
			e, has := m.Entries[name]
			if !has {
				return nil
			}
			known := slices.Clone(holes)
			if a.OfLimit() {
				known = append(known, "value", "limit")
			} else if !gone {
				known = append(known, "value")
			}
			if err := e.checkFilled(known); err != nil {
				return fault.Below(err, at)
			}
			if e.Event == nil || !e.Event.FromSensor {
				return nil
			}
			if !a.OfLimit() {
				return refuse(true, at, "an entry with the event of a sensor, which only a limit has")
			}
			for _, k := range s.h.Causes(a) {
				if s.sensorOf(k.Owner()) == nil {
					return refuse(true, at,
						"an entry with the event of a sensor, of a signal that no sensor record with thresholds "+
							"reads")
				}
			}
			return nil
		}
		return cmp.Or(told("/entry", l.Entry, false), told("/clear", l.Clear, true))
	})
}

// checkAlarmsIn is checkTold of every alarm of h for the set of a file, which the refusal names.
func (h *Hardware) checkAlarmsIn(file string, s *ControllerSet) error {
	t := h.Teller(s)
	err := fault.Values("alarms", h.Alarms, func(_ string, a Alarm) error { return t.checkTold(a) })
	if e, ok := errors.AsType[*fault.Error](err); ok {
		err = &fault.Error{Kind: e.Kind, At: e.At, Why: e.Why + ", in " + file}
	}
	return refusedBy(hardwareFile, err)
}

// checkAlarmsOf is CheckAlarmLogs of every alarm of h for the sets of a whole tree.
func (h *Hardware) checkAlarmsOf(sets []*ControllerSet) error {
	all := h.tellers(sets)
	return refusedBy(hardwareFile, fault.Values("alarms", h.Alarms, func(_ string, a Alarm) error {
		return h.checkAlarmLogs(a, all)
	}))
}
