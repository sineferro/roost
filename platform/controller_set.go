// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/statekey"
)

// ControllerSet is one controller's data at one level, and where its templates come from: its own capture, the
// exposing controller's capture it was seen in, or a stand-in set of the same controller. It holds the capabilities the
// set runs and its hand-written binding rows.
type ControllerSet struct {
	Header `yaml:",inline"`
	// Key is read only on a set of an exposed controller whose family reads the image's name, and given only there.
	Key           *Key   `yaml:"key,omitempty"`
	CapturedIn    string `yaml:"capturedIn"`
	TemplatesFrom string `yaml:"templatesFrom"`
	// Captures are the captures this set holds, the first its primary: the one a start answers from when it names none.
	Captures     []Capture    `yaml:"captures,omitempty"`
	Capabilities Capabilities `yaml:"capabilities"`
	// IPMI is there where the controller serves IPMI over LAN. Only a set of an exposed controller may state it.
	IPMI *IPMI `yaml:"ipmi,omitempty"`
	// Stated are hand-written binding rows; one wins over a generated row at the same place.
	Stated []StatedRow `yaml:"stated"`
}

// Capture is a capture a set holds: a roost machine's, with the switches the machine is on in when it was taken, or a
// sanitized capture the roost holds, by name. HostPower, Levels, States and Unit are the conditions it shows: the level of
// each controller it relays, the host's power, the named states of the platform's register, and the unit it is of. It may
// declare the defects the capture holds on purpose.
type Capture struct {
	Machine   string            `yaml:"machine,omitempty"`
	Sanitized string            `yaml:"sanitized,omitempty"`
	On        []string          `yaml:"on,omitempty"`
	Levels    map[string]string `yaml:"levels,omitempty"`
	HostPower HostPower         `yaml:"hostPower,omitempty"`
	States    []string          `yaml:"states,omitempty"`
	Unit      string            `yaml:"unit,omitempty"`
	Defects   []Defect          `yaml:"defects,omitempty"`
}

// StartsAt says whether the bundle has the relays at the levels c shows.
func (c Capture) StartsAt(b *Bundle) bool {
	for id, level := range c.Levels {
		if b.Controllers[id] != level {
			return false
		}
	}
	return true
}

// HostPower is the host's power a capture shows, when it is not on: none is on.
type HostPower string

// PowerOff is the host off.
const PowerOff HostPower = "off"

// Defect is the answers at a path the capture holds that strict JSON refuses: their path, and the one way they break. A
// path with a query names the one answer to that query, as a parent's expand that inlines a broken member.
type Defect struct {
	Path   string        `yaml:"path"`
	Breaks jsondoc.Fault `yaml:"breaks"`
}

// The bounds on the captures a set lists, on a capture's switches, levels and defects, and on the states a tree declares.
const (
	maxCaptures   = 16
	maxRefEntries = 64
	maxStates     = 64
)

// Key identifies a controller set by the name of the BMC image it runs.
type Key struct {
	Image Image `yaml:"image"`
}

// Image is the parts of a BMC image's name that its family's key names: the image's line and build channel, where it
// has them, and its version. A part the family's key does not name is empty.
type Image struct {
	Line    string `yaml:"line,omitempty"`
	Channel string `yaml:"channel,omitempty"`
	Version string `yaml:"version"`
}

// StatedRow is one hand-written binding row.
type StatedRow struct {
	At string `yaml:"at"`
	// Stated is true of every row: a hand-written row says nothing of it, and a generated one is set by its maker.
	Stated    bool   `yaml:"-"`
	Source    string `yaml:"source"`
	Transform string `yaml:"transform"`
	Form      string `yaml:"form"`
	// Shared lets the row's name stand at the authoritative places of several quantities, which then share it.
	Shared bool `yaml:"shared,omitempty"`
	// Words are what the row shows for words of the machine, in place of the ones they are shown as elsewhere.
	Words map[string]string `yaml:"words,omitempty"`
	// While is a guard: where it does not hold, the row shows Else, one of the texts it has, whatever its source holds.
	While string `yaml:"while,omitempty"`
	Else  string `yaml:"else,omitempty"`
	// Guard is While as it was read.
	Guard Guard `yaml:"-"`
}

var (
	// statedForms and statedTransforms are the words a hand-written binding row writes for how it writes a value and
	// what it does to it first.
	statedForms      = plain(binding.Forms)
	statedTransforms = plain(binding.Transforms)
)

func (h *Hardware) checkSet(file string, s *ControllerSet) error {
	if err := s.Capabilities.check(); err != nil {
		return refusedBy(file, err)
	}
	if err := h.limitThresholds(s.IPMI); err != nil {
		return refusedBy(file, err)
	}
	if s.IPMI != nil {
		if err := s.IPMI.check(); err != nil {
			return refusal(file, ErrMalformed, err.Error())
		}
		if s.IPMI.Boot != nil && s.Capabilities.BootOverride == nil {
			return refusal(file, ErrMalformed, "/ipmi/boot: a store for a set without the boot-override capability")
		}
		if err := s.IPMI.checkSEL(&s.Capabilities); err != nil {
			return refusal(file, ErrMalformed, err.Error())
		}
	}
	if err := h.checkWaits(s); err != nil {
		return refusedBy(file, err)
	}
	at := map[string]bool{}
	return refusedBy(file, fault.Each("stated", s.Stated, func(r StatedRow) error {
		twice := at[r.At]
		at[r.At] = true
		return cmp.Or(refuse(r.At == "", "/at", "left out"), refuse(twice, "/at", "the place of another row"), r.checkBinding(),
			r.checkOwner(h),
			word("/form", r.Form, slices.Concat([]string{""}, statedForms)),
			word("/transform", r.Transform, slices.Concat([]string{""}, statedTransforms)), r.checkWords(h), r.checkWhile(h))
	}))
}

func plain[T ~string](words []T) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = string(w)
	}
	return out
}

// checkBinding holds the place and the source of a row to the grammar that a node reads them by.
func (r StatedRow) checkBinding() error {
	at, err := binding.ParsePlace(r.At)
	if err != nil {
		return refuse(true, "/at", "a place that "+err.Error())
	}
	if _, err := binding.ParseSource(r.Source, at.Holes()); err != nil {
		return refuse(true, "/source", "a source that "+err.Error())
	}
	return nil
}

// checkWhile holds the guard of a row to one that the hardware can judge, and what it shows without it to a text of the row's.
func (r StatedRow) checkWhile(h *Hardware) error {
	if r.While == "" {
		return refuse(r.Else != "", "/while", "left out beside else")
	}
	_, err := h.Guard(r.While)
	shows := slices.ContainsFunc(h.states(r.key()), func(s string) bool { return r.Text(s) == r.Else })
	return cmp.Or(fault.Under(err, "while"), refuse(!shows, "/else", "a text that the row shows of no word of its source"))
}

// Text is what the row shows for w, a word that the machine holds at its source.
func (r StatedRow) Text(w string) string {
	if text, ok := r.Words[w]; ok {
		return text
	}
	return statekey.Rendered(r.key(), w)
}

// key is the key whose words the row shows: that of its source, and for the health that the limits of a signal give the signal's
// own sensor, that of a part's health.
func (r StatedRow) key() statekey.Key {
	if _, ok := binding.LimitedSignal(r.Source); ok {
		return statekey.Region(statekey.Unit, statekey.HealthRegion)
	}
	return statekey.Key(r.Source)
}

// checkOwner refuses a row of a health that the hardware gives nobody: of a signal without limits, a rollup where no alarm
// gives a health, or the health of a computer that no alarm gives one. A source with a hole in it is held to that by who
// reads the capture.
func (r StatedRow) checkOwner(h *Hardware) error {
	if strings.Contains(r.Source, "{") {
		return nil
	}
	if signal, ok := binding.LimitedSignal(r.Source); ok {
		if _, limited := h.LimitsOf(signal); !limited {
			return &fault.Error{Kind: ErrReference, At: "/source", Why: "a signal that has no limits"}
		}
		return nil
	}
	p := statekey.Key(r.Source).Parts()
	_, computer := h.Computers[p.Owner]
	ruled := p.Name == statekey.Condition || p.Name == statekey.HealthRollup || computer && p.Name == statekey.HealthRegion
	if p.Class == statekey.RegionKey && ruled && !h.mirrors(statekey.Key(r.Source)) {
		return &fault.Error{Kind: ErrReference, At: "/source", Why: "a health that no alarm gives"}
	}
	return nil
}

// checkWords holds the words of a row to those that its source's key may hold, and what the key is shown as to one text for
// each, by which a capture is read back.
func (r StatedRow) checkWords(h *Hardware) error {
	if r.Words == nil {
		return nil
	}
	states, shown := h.states(r.key()), map[string]bool{}
	for _, s := range states {
		text := r.Text(s)
		if shown[text] {
			return refuse(true, "/words", "one text for two words of the source")
		}
		shown[text] = true
	}
	return cmp.Or(refuse(len(r.Words) == 0, "/words", "written with none"), refuse(states == nil, "/words",
		"words of a source that has no list of them"), fault.Values("words", r.Words, func(w, text string) error {
		return cmp.Or(word("", w, states), refuse(!value(text), "", noValue))
	}))
}
