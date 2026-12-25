// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"slices"
	"time"

	"github.com/sineferro/roost/internal/fault"
)

// The words of a load ladder: where its last state holds, and the acts that clear it.
const (
	scopeSurface    = "surface"
	ScopeController = "controller"
	ClearManager    = "manager-reset"
	ClearController = "controller-reset"
	ClearAC         = "ac-cycle"
)

// The scopes of a ladder's last state, and the acts that clear a state its load reached.
var (
	loadScopes = []string{scopeSurface, ScopeController}
	LoadClears = []string{ClearManager, ClearController, ClearAC}
)

// The bounds on a load ladder's step.
const (
	maxLoadDelay = time.Hour
	maxRetry     = 24 * time.Hour
)

// Ladder is the controller's load ladder. The requests it answers and the connections it holds raise it a step at a
// time, in this order: slower answers, then refusals, then connections taken and left silent, then the last state, each
// step reached once its `when` holds and the step below it is reached; a step not stated is passed over. A step steps
// back down as its `when` stops holding, or as its `for` ends, to the highest step below it whose `when` still holds.
// The last state draws, from the node's seed, self-recovery, by the chance `recovers`, or stuck: a recovering
// controller restarts, its sessions ending, and answers once it has booted; a stuck one answers nothing until an act of
// `clears`. The exposing controller's states are those of its Redfish surface. A relayed controller's states show to
// clients through the exposing controller, slower answers as slower answers and every other as its not-ready form; it
// counts only the requests relayed to it, and states no connections.
type Ladder struct {
	// Slow answers each request `delay` later.
	Slow *LadderStep `yaml:"slow,omitempty"`
	// Refusing answers each request with the controller's own error at `status`, 503 by default or 429, which states
	// `retryAfter`.
	Refusing *LadderStep `yaml:"refusing,omitempty"`
	// Silent takes connections and reads nothing from them; a step above it counts the connections alone.
	Silent *LadderStep `yaml:"silent,omitempty"`
	// Last is the state the ladder ends in, which states `recovers` and no `for`.
	Last *LadderStep `yaml:"last,omitempty"`
	// ServedOnly counts only the requests the controller answers with anything but 404, a 401 or 403 among them; without
	// it every request counts.
	ServedOnly bool `yaml:"servedOnly,omitempty"`
	// Scope is where a stuck last state holds: `surface`, the default, where a reset of the controller also ends it, or
	// `controller`, where only the acts of `clears` do.
	Scope string `yaml:"scope,omitempty"`
	// Clears are the acts that end a state the load reached, each once: `manager-reset` (through the Redfish service, while
	// it answers), `controller-reset` and `ac-cycle`, every one by default. Self-recovery always ends it.
	Clears []string `yaml:"clears,omitempty"`
}

// LadderStep is one step of a load ladder.
type LadderStep struct {
	// When is the load that reaches the step, as a surface trigger states it.
	When *SurfaceWhen `yaml:"when"`
	// For ends the step after this long: over zero and at most a day.
	For *time.Duration `yaml:"for,omitempty"`
	// Delay is how much later a slow step answers: over zero and at most an hour.
	Delay time.Duration `yaml:"delay,omitempty"`
	// Status is a refusing step's status: 503 or 429.
	Status int `yaml:"status,omitempty"`
	// RetryAfter is the `Retry-After` of a 429, in whole seconds from 1s to a day.
	RetryAfter time.Duration `yaml:"retryAfter,omitempty"`
	// Recovers is the chance the last step recovers by itself: from 0 to 1.
	Recovers *float64 `yaml:"recovers,omitempty"`
}

// Steps are the steps the ladder states, in its order, and their names.
func (l *Ladder) Steps() (steps []*LadderStep, names []string) {
	for i, s := range []*LadderStep{l.Slow, l.Refusing, l.Silent, l.Last} {
		if s != nil {
			steps, names = append(steps, s), append(names, loadSteps[i])
		}
	}
	return steps, names
}

// Clearing says whether act ends a state the load reached.
func (l *Ladder) Clearing(act string) bool {
	return len(l.Clears) == 0 || slices.Contains(l.Clears, act)
}

var loadSteps = []string{"slow", "refusing", "silent", "last"}

// fits says whether the ladder can be climbed on a relayed controller, which holds no connection of its own, or on an
// exposing one, whose silent surface reads no request.
func (l *Ladder) fits(relayed bool) bool {
	steps, _ := l.Steps()
	if relayed {
		return !slices.ContainsFunc(steps, func(s *LadderStep) bool { return s.When.Connections != nil })
	}
	return l.Silent == nil || l.Last == nil || l.Last.When.Connections != nil
}

func (l *Ladder) check() error {
	steps, names := l.Steps()
	if len(steps) == 0 {
		return refuse(true, "", "no step: it has slow, refusing, silent or last")
	}
	for i, s := range steps {
		if err := s.check(names[i]); err != nil {
			return fault.Under(err, names[i])
		}
	}
	return cmp.Or(word("/scope", l.Scope, slices.Concat([]string{""}, loadScopes)),
		fault.Each("clears", l.Clears, func(w string) error { return word("", w, LoadClears) }), once("clears", l.Clears))
}

// check holds the step called name to the fields that step takes.
func (s *LadderStep) check(name string) error {
	slow, refusing, last := name == "slow", name == "refusing", name == "last"
	return cmp.Or(s.When.check(false), refuse(last && s.For != nil, "/for", "given of the last state"),
		refuse(s.For != nil && (*s.For <= 0 || *s.For > MaxSurfaceFor), "/for", noDay),
		refuse(!slow && s.Delay != 0, "/delay", "given of a step that is not slow"),
		refuse(slow && (s.Delay <= 0 || s.Delay > maxLoadDelay), "/delay", noHour),
		refuse(!refusing && s.Status != 0, "/status", "given of a step that is not refusing"),
		refuse(!refusing && s.RetryAfter != 0, "/retryAfter", "given of a step that is not refusing"),
		refuse(s.Status != 0 && s.Status != 503 && s.Status != 429, "/status", "neither 503 nor 429"),
		refuse(s.Status == 429 && s.RetryAfter == 0, "/retryAfter", "left out, where the status is 429"),
		refuse(s.Status != 429 && s.RetryAfter != 0, "/retryAfter", "given, where the status is not 429"),
		refuse(s.RetryAfter < 0 || s.RetryAfter > maxRetry || s.RetryAfter%time.Second != 0, "/retryAfter",
			"not whole seconds from 1s to a day"),
		refuse(last && s.Recovers == nil, "/recovers", "left out of the last state"),
		refuse(!last && s.Recovers != nil, "/recovers", "given of a step that is not the last"),
		refuse(last && s.Recovers != nil && !(*s.Recovers >= 0 && *s.Recovers <= 1), "/recovers", "outside 0 to 1"))
}
