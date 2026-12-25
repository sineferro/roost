// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// The effects a desync rule may match, which are the machine's acts as a controller issues them, and the events a
// deferred effect may wait for.
var (
	DesyncEffects = []string{"power-on", "power-off", "power-cycle", "boot-override", "boot-order", "settings", "media",
		"firmware-write", "choice"}
	desyncUntil = []string{"host-reset", "dc-cycle", "ac-cycle", "controller-reset", "power-on"}
)

// hostEvents are the events a deferred effect may wait for that happen to the controller's computer.
var hostEvents = []string{"host-reset", "dc-cycle", "power-on"}

// The outcomes of a desynced effect and what the controller reports of it.
const (
	DesyncDropped  = "dropped"
	DesyncDeferred = "deferred"
	ReportsAsked   = "asked"
	ReportsTruth   = "truth"
)

// Desync is the effects a controller may drop or defer: it answers the write or the action with success, and then
// either does nothing or does it at a later event. Which attempts desync is armed by the operator, or stated by a
// pattern.
type Desync struct {
	// Effects are the rules, one for each effect the controller may desync.
	Effects []DesyncEffect `yaml:"effects"`
}

// DesyncEffect is one rule.
type DesyncEffect struct {
	// Effect is the machine's act as a controller issues it.
	Effect string `yaml:"effect"`
	// Outcome is dropped, where the success answer stands and nothing is done, or deferred, where it is done at Until.
	Outcome string `yaml:"outcome"`
	// Until is the event a deferred effect waits for: of the controller's own computer, of the controller itself for
	// controller-reset, and for ac-cycle of the node's mains, an AC cycle of any computer or the mains restored.
	Until string `yaml:"until,omitempty"`
	// Reports is what the controller shows of an effect it desyncs: the truth, or the value that was asked, which only a
	// stored value can show.
	Reports string `yaml:"reports,omitempty"`
	// Pattern, when given, makes the rule apply on its own; without it the rule applies only when armed.
	Pattern *DesyncPattern `yaml:"pattern,omitempty"`
}

// DesyncPattern says which attempts of an effect desync: every Every-th one from the Offset-th, counting from 0, or
// each with Probability, drawn from the node's seed.
type DesyncPattern struct {
	// Every is the period: one attempt of Every desyncs.
	Every int `yaml:"every,omitempty"`
	// Offset is which attempt of the period, counting from 0.
	Offset int `yaml:"offset,omitempty"`
	// Probability is the chance an attempt desyncs, above 0 and at most 1.
	Probability float64 `yaml:"probability,omitempty"`
}

func (d *Desync) check() error {
	if len(d.Effects) == 0 {
		return refuse(true, "/effects", "no rule")
	}
	var seen []string
	return fault.Each("effects", d.Effects, func(e DesyncEffect) error {
		twice := slices.Contains(seen, e.Effect)
		seen = append(seen, e.Effect)
		return cmp.Or(refuse(twice, "/effect", repeated), e.check())
	})
}

// check refuses a rule of no known effect or outcome, one that waits where it does not defer or for the event it is itself,
// one that reports the asked value of an effect that is no stored one, and a pattern of no one kind within its bounds.
func (e DesyncEffect) check() error {
	defers := e.Outcome == DesyncDeferred
	if err := cmp.Or(word("/effect", e.Effect, DesyncEffects), word("/outcome", e.Outcome,
		[]string{DesyncDropped, DesyncDeferred}),
		refuse(defers && e.Until == "", "/until", "left out, where the outcome is deferred"),
		refuse(!defers && e.Until != "", "/until", "given, where the outcome is not deferred"),
		word("/until", e.Until, slices.Concat([]string{""}, desyncUntil)),
		refuse(e.Effect == "power-on" && e.Until == "power-on", "/until", "the event of the effect itself"),
		word("/reports", e.Reports, []string{"", ReportsAsked, ReportsTruth}),
		refuse(e.Reports == ReportsAsked && strings.HasPrefix(e.Effect, "power-"), "/reports",
			"asked, of an effect that is no stored value")); err != nil || e.Pattern == nil {
		return err
	}
	p := *e.Pattern
	if p.Every != 0 {
		return cmp.Or(refuse(p.Probability != 0, "/pattern", "an every and a probability"),
			refuse(p.Every < 0, "/pattern/every", "below zero"),
			refuse(p.Offset < 0 || p.Offset >= p.Every, "/pattern/offset", "outside 0 to every less one"))
	}
	return cmp.Or(refuse(p.Offset != 0, "/pattern/offset", "given with no every"),
		refuse(!(p.Probability > 0 && p.Probability <= 1), "/pattern",
			"neither an every nor a probability above 0 and at most 1"))
}
