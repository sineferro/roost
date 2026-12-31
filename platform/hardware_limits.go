// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// LimitRule is a rule of limits, for every signal that Of fits: at least one limit, each in the unit of the signal. A reading
// passes a limit at its number, and is back once it is on the other side by more than the Hysteresis.
type LimitRule struct {
	// Of is a signal's id, which may have holes.
	Of string `yaml:"of"`
	// From says where the numbers come from.
	From          string      `yaml:"from"`
	LowerFatal    LimitNumber `yaml:"lower-fatal,omitempty"`
	LowerCritical LimitNumber `yaml:"lower-critical,omitempty"`
	LowerCaution  LimitNumber `yaml:"lower-caution,omitempty"`
	UpperCaution  LimitNumber `yaml:"upper-caution,omitempty"`
	UpperCritical LimitNumber `yaml:"upper-critical,omitempty"`
	UpperFatal    LimitNumber `yaml:"upper-fatal,omitempty"`
	Hysteresis    LimitNumber `yaml:"hysteresis,omitempty"`
	// TurnsOff is by limit the computer that the machine turns off while the limit is passed.
	TurnsOff map[string]string `yaml:"turnsOff,omitempty"`
}

// Thresholds are what becomes of the numbers of limits that somebody changed while the machine runs.
type Thresholds struct {
	// Volatile has them be what they were at first once the controller is reset or loses its power.
	Volatile bool `yaml:"volatile"`
}

// VolatileThresholds says whether h forgets changed thresholds at a reset of the controller.
func (h *Hardware) VolatileThresholds() bool { return h.Thresholds != nil && h.Thresholds.Volatile }

// LimitNumber is a plain number, or Captured, by the Text that its file has; the zero value is one that is left out.
type LimitNumber struct{ Text string }

// Captured is the text of a limit's number that the capture shows, at the place of the row that binds it.
const Captured = "captured"

// Captured says whether the capture shows the number.
func (l LimitNumber) Captured() bool { return l.Text == Captured }

// given says whether the file has the number.
func (l LimitNumber) given() bool { return l.Text != "" }

// UnmarshalYAML reads a LimitNumber.
func (l *LimitNumber) UnmarshalYAML(n *yaml.Node) error {
	_, _, number := signal.Number(n.Value)
	number = number && (n.Tag == "!!int" || n.Tag == "!!float")
	if n.Kind != yaml.ScalarNode || !number && n.Value != Captured {
		return errLimitNumber
	}
	l.Text = n.Value
	return nil
}

var errLimitNumber = errors.New("a limit that is no plain number of up to 9 digits and 6 decimals, nor the word captured")

// Value is the number in millionths, 0 for one that is captured or left out.
func (l LimitNumber) Value() int64 {
	v, _, _ := signal.Number(l.Text)
	return v
}

// The most rules of limits, and the most signals that have limits.
const maxRules, maxLimited = 64, 1024

// StatedLimit is a limit that a rule states.
type StatedLimit struct {
	Limit  string // its word, such as statekey.UpperCritical
	Number LimitNumber
}

// Stated are the limits that r states, from the lowest to the highest.
func (r LimitRule) Stated() []StatedLimit {
	var out []StatedLimit
	for i, n := range []LimitNumber{r.LowerFatal, r.LowerCritical, r.LowerCaution, r.UpperCaution, r.UpperCritical,
		r.UpperFatal} {
		if n.given() {
			out = append(out, StatedLimit{statekey.Limits[i], n})
		}
	}
	return out
}

// Number is what r states of one limit, zero for one that it does not state.
func (r LimitRule) Number(limit string) LimitNumber {
	for _, s := range r.Stated() {
		if s.Limit == limit {
			return s.Number
		}
	}
	return LimitNumber{}
}

// isUpper says whether a reading passes the limit on its way up.
func isUpper(limit string) bool { return strings.HasPrefix(limit, "upper-") }

// Passed says whether a signal at reading is past a limit whose number is number, where stood says whether it was before.
// Reading, number and hysteresis are in millionths of the signal's unit.
func Passed(limit string, reading, number, hysteresis int64, stood bool) bool {
	beyond := reading - number
	if !isUpper(limit) {
		beyond = -beyond
	}
	if stood {
		return beyond >= -hysteresis
	}
	return beyond >= 0
}

// Limited are the signals that have limits, each with the name of the rule that is its.
func (h *Hardware) Limited() map[string]string {
	out := map[string]string{}
	for name, r := range h.Limits {
		for id := range h.Signals {
			if _, fits := binding.Match(r.Of, id); fits {
				out[id] = name
			}
		}
	}
	return out
}

// LimitsOf is the rule of limits of one signal, and whether it has one.
func (h *Hardware) LimitsOf(signal string) (LimitRule, bool) {
	if _, ok := h.Signals[signal]; !ok {
		return LimitRule{}, false
	}
	for _, r := range h.Limits {
		if _, fits := binding.Match(r.Of, signal); fits {
			return r, true
		}
	}
	return LimitRule{}, false
}

// hasLimit says whether the signal has the limit.
func (h *Hardware) hasLimit(signal, limit string) bool {
	r, _ := h.LimitsOf(signal)
	return r.Number(limit).given()
}

// checkLimits holds the rules of limits to their forms, to signals that g can judge, and each signal to one rule.
func (h *Hardware) checkLimits(g *signal.Graph) error {
	held := map[string]bool{}
	err := cmp.Or(refuse(len(h.Limits) > maxRules, "/limits", "more than 64 rules"),
		fault.Values("limits", h.Limits, func(name string, r LimitRule) error {
			_, err := binding.Holes(r.Of)
			if errors.Is(err, binding.ErrRow) {
				err = refuse(true, "/of", "not the id of a signal, in which a hole is written {i} or {name*}, with one at most "+
					"between two dots")
			} else if err != nil {
				err = refuse(true, "/of", "a signal that "+err.Error())
			}
			if err := cmp.Or(refuse(!IsName(name), "", "a name that is not a plain name"), err, r.check()); err != nil {
				return err
			}
			fits := 0
			for _, s := range g.Signals {
				if _, ok := binding.Match(r.Of, s.ID); !ok {
					continue
				}
				twice := held[s.ID]
				held[s.ID] = true
				fits++
				if err := cmp.Or(refuse(twice, "/of", "a signal that another rule has"),
					refuse(s.Fixed != "", "/of", "a signal in exponent form, which has no value to judge")); err != nil {
					return err
				}
				for _, word := range append([]string{statekey.UpperHysteresis, statekey.LowerHysteresis}, statekey.Limits...) {
					if _, both := h.Signals[s.ID+"."+word]; both {
						return refuse(true, "/of", "a signal beside one that has the name of its limit or hysteresis")
					}
				}
			}
			if fits == 0 {
				return &fault.Error{Kind: ErrReference, At: "/of", Why: noSignal}
			}
			return fault.Values("turnsOff", r.TurnsOff, func(limit, computer string) error {
				if _, ok := h.Computers[computer]; !ok {
					return &fault.Error{Kind: ErrReference, Why: "no computer of the hardware"}
				}
				return refuse(!r.Number(limit).given(), "", "a limit that the rule does not state")
			})
		}), refuse(len(held) > maxLimited, "/limits", "more than 1024 signals"))
	if err != nil {
		return refusedBy(hardwareFile, err)
	}
	for _, s := range g.Signals {
		for _, l := range s.Limits {
			if id, limit, ok := statekey.CutLimit(l); !ok || !h.hasLimit(id, limit) {
				return reference("/signals/"+fault.Key(s.ID)+"/from", "a limit that no rule of limits states")
			}
		}
	}
	return nil
}

// noSignal is why a name that has to be a signal's is refused.
const noSignal = "a name of no signal"

func (r LimitRule) check() error {
	stated := r.Stated()
	if err := cmp.Or(refuse(len(stated) == 0, "", "no limit"), word("/from", r.From, numberFrom),
		refuse(r.Hysteresis.Captured(), "/hysteresis", "no number"),
		refuse(r.Hysteresis.Value() < 0, "/hysteresis", "below zero"),
		refuse(r.TurnsOff != nil && len(r.TurnsOff) == 0, "/turnsOff", "written with none")); err != nil {
		return err
	}
	at, why := r.Disorder(func(s StatedLimit) (int64, bool) { return s.Number.Value(), !s.Number.Captured() })
	return refuse(why != "", "/"+at, why)
}

// Disorder is the first limit whose number is not above that of the one below it, or hysteresis where a reading could be back
// past a limit of one side only by passing one of the other, and why it is refused; both are empty where all is in order. It
// leaves out a limit that number has none for.
func (r LimitRule) Disorder(number func(StatedLimit) (int64, bool)) (at, why string) {
	low, below := "", int64(0)
	for _, s := range r.Stated() {
		n, known := number(s)
		if !known {
			continue
		}
		crosses := low != "" && isUpper(low) != isUpper(s.Limit)
		switch {
		case low != "" && (n < below || n == below && crosses):
			return s.Limit, "not above " + low
		case crosses && n-below <= r.Hysteresis.Value():
			return "hysteresis", "as wide as " + low + " and " + s.Limit + " are apart, so that no reading is back from both"
		}
		low, below = s.Limit, n
	}
	return "", ""
}

// InventedLimits is a line for each rule of limits whose numbers nobody measured or published, as a report lists what no capture
// supplied.
func (h *Hardware) InventedLimits() []profile.Sourced {
	var out []profile.Sourced
	for _, name := range slices.Sorted(maps.Keys(h.Limits)) {
		r := h.Limits[name]
		if r.From != Invented {
			continue
		}
		var says []string
		for _, s := range r.Stated() {
			says = append(says, s.Limit+" "+s.Number.Text)
		}
		if r.Hysteresis.given() {
			says = append(says, "hysteresis "+r.Hysteresis.Text)
		}
		out = append(out, profile.Sourced{Name: "limit " + name, Value: strings.Join(says, ", "), From: profile.Provisional})
	}
	return out
}
