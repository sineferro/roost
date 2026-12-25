// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/signal"
)

var (
	// sentDown are the events a computer sends its parts, and powerLoss those that end a part's apply.
	sentDown  = []string{"power-off", "standby", "dc-cycle", "host-reset", "perst", "power-on"}
	powerLoss = []string{"ac-loss", "ac-cycle", "power-off", "standby", "dc-cycle"}
)

// Through is every event part can go through: a loss of AC, which takes its power, and an AC cycle, as every part
// can; what its chart takes of what is sent down it, or, with no chart, what the chart of the nearest board carrying it
// takes; a computer's own requests and resets; a component's reseat; and the reset of a controller that flashes it.
func (h *Hardware) Through(part string) []string {
	out := []string{"ac-loss", "power-off", "ac-restore", "ac-cycle"}
	if _, ok := h.Computers[part]; ok {
		out = append(out, Requests...)
	}
	if h.has(part) {
		out = append(out, "reseat")
	}
	board := part
	for _, charted := h.Statechart[board]; !charted && h.Components[board].Board != ""; {
		board = h.Components[board].Board
		_, charted = h.Statechart[board]
	}
	out = append(out, h.taken(board)...)
	if h.flashed(part) {
		out = append(out, "controller-reset")
	}
	return out
}

// taken is what part takes, as its chart maps them, of the events sent down to it: the node's, and a computer's to
// what it holds, each as every part above it passed it on.
func (h *Hardware) taken(part string) []string {
	ch := h.Statechart[part]
	sent := []string{"ac-loss", "ac-restore"}
	if ch.Parent != "" {
		sent = h.taken(ch.Parent)
		if _, computer := h.Computers[ch.Parent]; computer {
			sent = slices.Concat(sent, sentDown, []string{"ac-cycle"})
		}
	}
	return ch.passes(sent)
}

// fromHost is what part takes of the events a computer sends down the chart, as each part above it passes them on.
func (h *Hardware) fromHost(part string) []string {
	ch := h.Statechart[part]
	if ch.Parent == "" {
		return nil
	}
	sent := sentDown
	if _, computer := h.Computers[ch.Parent]; !computer {
		sent = h.fromHost(ch.Parent)
	}
	return ch.passes(sent)
}

// passes is what a part makes of the events in sent, as its chart maps those it takes from its parent.
func (c Chart) passes(sent []string) []string {
	var out []string
	for _, ev := range sent {
		if act, ok := c.ParentEvents[ev]; ok && act != Propagate {
			out = append(out, act)
		} else if ok {
			out = append(out, ev)
		}
	}
	return out
}

// flashed says whether a controller writes firmware or a choice of part.
func (h *Hardware) flashed(part string) bool {
	c := h.Components[part]
	return len(c.Firmware)+len(c.Choices) > 0 &&
		slices.ContainsFunc(slices.Collect(maps.Values(h.Wiring)), func(w Wiring) bool { return w.flashes(part) })
}

// flashes says whether the controller wired so writes part.
func (w Wiring) flashes(part string) bool {
	return slices.ContainsFunc(w.Flash, func(p string) bool { ok, _ := path.Match(p, part); return ok })
}

// checkEvents holds what waits on an event to one that comes: each that resets a counter reaches the counter's part, and each
// that ends a condition or a kept health some part, as a controller's reset that realises a choice reaches the choice's part. It
// holds a part with a controller's own image, which sits on standby power, apart from the events of a computer that take power:
// only the loss of AC does.
func (h *Hardware) checkEvents(g *signal.Graph) error {
	for _, id := range slices.Sorted(maps.Keys(h.Components)) {
		own := h.flashed(id) && slices.ContainsFunc(h.Components[id].Firmware, func(fw string) bool {
			r, _ := h.FirmwareRule(id, fw)
			return r.RealisedBy == "controller-reset"
		})
		if own && slices.ContainsFunc(h.fromHost(id), func(ev string) bool { return slices.Contains(powerLoss, ev) }) {
			return malformed("/statechart/"+fault.Key(id)+"/parentEvents",
				"a chart that takes the host's power from a part holding a controller's own image")
		}
		if err := fault.Values("choices", h.Components[id].Choices, func(_ string, ch Choice) error {
			return fault.Each("realisedBy", ch.RealisedBy, func(class string) error {
				return refuse(class == "controller-reset" && !h.flashed(id), "",
					"a controller's reset of a part that no controller flashes")
			})
		}); err != nil {
			return refusedBy(hardwareFile, fault.Below(err, "/components/"+fault.Key(id)))
		}
	}
	went := map[string][]string{}
	through := func(part string) []string {
		if went[part] == nil {
			went[part] = h.Through(part)
		}
		return went[part]
	}
	for _, row := range slices.Sorted(maps.Keys(h.Counters)) {
		r := h.Counters[row]
		for _, s := range g.Signals {
			if !slices.ContainsFunc(r.Signals, func(p string) bool { ok, _ := path.Match(p, s.ID); return ok }) {
				continue
			}
			part, _, _ := strings.Cut(s.ID, ".")
			if i := slices.IndexFunc(r.ResetOn, func(ev string) bool { return !slices.Contains(through(part), ev) }); i >= 0 {
				return malformed("/counters/"+fault.Key(row)+"/resetOn/"+strconv.Itoa(i),
					"a reset event that the part of a counter never goes through")
			}
		}
	}
	reached := func(ev string) error {
		for id := range h.Components {
			if slices.Contains(through(id), ev) {
				return nil
			}
		}
		return refuse(true, "", "an event that no part goes through")
	}
	return refusedBy(hardwareFile, fault.Under(cmp.Or(fault.Each("conditionClearedOn", h.Faults.ConditionClearedOn, reached),
		fault.Each("keptClearedOn", h.Faults.KeptClearedOn, reached)), "faults"))
}
