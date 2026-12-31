// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"errors"
	"maps"
	"slices"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// How a capture contradicts the limits of its hardware.
var (
	ErrLimitNumber = errors.New("shows another number than the hardware file has for the limit, or none without an exponent")
	ErrLimitHealth = errors.New("shows a better health than a limit gives that the captured reading passed")
	ErrLimitless   = errors.New("shows the health of a signal that has no limits")
	ErrLimitOrder  = errors.New("shows a number that is not in order with the other limits of its signal, or too near to one")
	ErrLimitUnseen = errors.New("a limit is captured, and no stated row shows its number")
)

// CheckLimits holds bound, the places that Expand binds for the stated rows over a capture, to the limits of h: a number that
// the capture shows is the one that h has, each number that h leaves to the capture is shown, and in order with the others, a
// row shows the limits' health only of a signal that has some, and no sensor, part, computer or rollup is shown better than a
// limit makes it that a reading of the capture is past. A refusal names the row where one is at fault. ErrLimitHealth comes
// last, when all else holds, for a caller that takes such a capture all the same.
func CheckLimits(h *platform.Hardware, rows []platform.StatedRow, bound map[string]StatedRow) error {
	limited := h.Limited()
	shown := map[Source][]StatedRow{}
	for _, at := range slices.Sorted(maps.Keys(bound)) {
		r := bound[at]
		if id, ok := binding.LimitedSignal(string(r.Source)); ok && limited[id] == "" {
			return refused(r.Index, ErrLimitless)
		}
		shown[r.Source] = append(shown[r.Source], r)
	}
	number := func(k statekey.Key) (int64, bool) {
		for _, r := range shown[SourceOf(k)] {
			if v, _, ok := signal.Number(r.Captured.Text); ok {
				return v, true
			}
		}
		return 0, false
	}
	passed := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(limited)) {
		rule, _ := h.LimitsOf(id)
		reading, read := number(statekey.Quantity(id))
		numbers := map[string]int64{}
		for _, l := range rule.Stated() {
			k := statekey.LimitNumber(id, l.Limit)
			for _, r := range shown[SourceOf(k)] {
				v, _, ok := signal.Number(r.Captured.Text)
				if !ok || !l.Number.Captured() && v != l.Number.Value() {
					return refused(r.Index, ErrLimitNumber)
				}
			}
			at := l.Number.Value()
			if l.Number.Captured() {
				if len(shown[SourceOf(k)]) == 0 {
					return ErrLimitUnseen
				}
				at, _ = number(k)
			}
			numbers[l.Limit] = at
			if read && platform.Passed(l.Limit, reading, at, rule.Hysteresis.Value(), false) {
				passed[id] = append(passed[id], l.Limit)
			}
		}
		if at, _ := rule.Disorder(func(l platform.StatedLimit) (int64, bool) { return numbers[l.Limit], true }); at != "" {
			return refused(capturedRow(rule, at, func(limit string) []StatedRow {
				return shown[SourceOf(statekey.LimitNumber(id, limit))]
			}), ErrLimitOrder)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(passed)) {
		given := map[Source]string{}
		worsen := func(s Source, health string) {
			if slices.Index(statekey.Healths, health) > slices.Index(statekey.Healths, given[s]) {
				given[s] = health
			}
		}
		for _, limit := range passed[id] {
			worsen(Source(binding.LimitPrefix+id), statekey.LimitHealth(limit))
			for _, a := range h.Alarms {
				owner := a.Worsens(statekey.Limit(id, limit))
				if owner == "" || !a.On() {
					continue
				}
				worsen(SourceOf(statekey.Region(owner, statekey.HealthRegion)), a.Health.Is)
				for _, above := range h.RolledUp(owner) {
					worsen(SourceOf(statekey.Region(above, statekey.HealthRollup)), a.Health.Is)
				}
			}
		}
		for _, s := range slices.Sorted(maps.Keys(given)) {
			better := statekey.Healths[:slices.Index(statekey.Healths, given[s])]
			for _, r := range shown[s] {
				if slices.ContainsFunc(better, func(w string) bool { return r.Captured.Text == rows[r.Index].Text(w) }) {
					return refused(r.Index, ErrLimitHealth)
				}
			}
		}
	}
	return nil
}

// capturedRow is the row to name where the numbers of rule are out of order at: that of the limit itself, or else the first
// that shows a captured one, as the file has the others in order.
func capturedRow(rule platform.LimitRule, at string, shown func(limit string) []StatedRow) int {
	first := -1
	for _, l := range rule.Stated() {
		if l.Number.Captured() && (first < 0 || l.Limit == at) {
			first = shown(l.Limit)[0].Index
		}
	}
	return first
}
