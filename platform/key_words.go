// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"slices"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// presences are the texts of a part's presence.
var presences = []string{"present", "absent"}

// fits are the keys, of all that the hardware has, that a pattern fits. What a computer has at a port or a slot and what its
// settings are called is named by the capture, as are the ports of a card, so that any name does there.
func (h *Hardware) fits(pattern string) []statekey.Key {
	class := ""
	if i := strings.IndexByte(pattern, ':'); i >= 0 {
		class = pattern[:i+1]
	}
	tail := ""
	if parts := strings.SplitN(pattern[len(class):], ".", 3); len(parts) == 3 {
		tail = binding.Sample(parts[2])
	}
	// The owner and the word are asked first: a machine has hundreds of owners, and each of them dozens of keys to write out.
	owner, word, _ := strings.Cut(pattern[len(class):], ".")
	owners := h.owners(owner)
	fitting := func(words []string) []string {
		return slices.DeleteFunc(words, func(is string) bool { _, ok := binding.Match(word, is); return !ok })
	}
	var out []statekey.Key
	add := func(keys ...statekey.Key) {
		for _, k := range keys {
			if _, ok := binding.Match(pattern, k.String()); ok {
				out = append(out, k)
			}
		}
	}
	switch class {
	case "q:":
		for id := range h.Signals {
			add(statekey.Quantity(id))
		}
		for id := range h.Limited() {
			r, _ := h.LimitsOf(id)
			for _, s := range r.Stated() {
				add(statekey.LimitNumber(id, s.Limit))
			}
		}
		for _, id := range owners {
			if !h.has(id) {
				continue
			}
			add(statekey.Serial(id), statekey.PartNumber(id), statekey.UUID(id), statekey.NodeGUID(id),
				statekey.MAC(id, tail), statekey.GUID(id, tail))
		}
	case "i:":
		for id, s := range h.Signals {
			if s.Input {
				add(statekey.Input(id))
			}
		}
	case binding.LimitPrefix:
		for id := range h.Limited() {
			r, _ := h.LimitsOf(id)
			for _, s := range r.Stated() {
				add(statekey.Limit(id, s.Limit))
			}
		}
	case "f:":
		for id := range h.Signals {
			add(statekey.Held(id), statekey.Biased(id))
		}
		words := fitting(slices.Clone(statekey.FaultWords))
		for _, id := range owners {
			for _, f := range words {
				add(statekey.Faulted(id, f))
			}
		}
	case "":
		words := fitting(slices.Concat(statekey.RegionWords, statekey.ItemWords))
		for _, id := range owners {
			for _, region := range words {
				add(statekey.Region(id, region))
			}
			names := slices.Clone(h.Components[id].Firmware)
			for name := range h.Components[id].Choices {
				names = append(names, name)
			}
			for _, name := range names {
				add(statekey.Slot(id, name, statekey.Active), statekey.Slot(id, name, statekey.Pending))
			}
		}
		for _, id := range owners {
			if _, computer := h.Computers[id]; !computer {
				continue
			}
			add(statekey.Unplugged(id, tail), statekey.LinkDown(id, tail), statekey.Attached(id, tail),
				statekey.Staged(id, tail), statekey.Setting(id, tail))
		}
	}
	return out
}

// owners are the node, the computers and the parts whose name a pattern fits.
func (h *Hardware) owners(pattern string) []string {
	_, computer := h.Computers[pattern]
	switch {
	case pattern == statekey.Unit || computer || h.has(pattern):
		return []string{pattern}
	case !strings.Contains(pattern, "{"):
		return nil
	}
	var owners []string
	add := func(id string) {
		if _, ok := binding.Match(pattern, id); ok {
			owners = append(owners, id)
		}
	}
	add(statekey.Unit)
	for id := range h.Computers {
		add(id)
	}
	for id := range h.Components {
		add(id)
	}
	return owners
}

// wordsOf are the texts that a source, or a key that may have holes, can have, nil where it has any text.
func (h *Hardware) wordsOf(source string) []string {
	if strings.HasPrefix(source, binding.PartPrefix) {
		return presences
	}
	if !strings.Contains(source, "{") {
		return h.states(StatedRow{Source: source}.key())
	}
	var out []string
	for _, k := range h.fits(source) {
		states := h.states(k)
		if states == nil {
			return nil
		}
		for _, s := range states {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// checkWaits refuses, in a sensor's states, a text that the source never has, at which nothing would ever come, and a sensor of a
// signal in exponent form.
func (h *Hardware) checkWaits(s *ControllerSet) error {
	held := func(at, source, text string) error {
		words := h.wordsOf(source)
		if words == nil {
			return nil
		}
		return word(at, text, words)
	}
	if s.IPMI == nil {
		return nil
	}
	return fault.Each("ipmi/sdr", s.IPMI.SDR, func(r IPMIRecord) error {
		if r.Reading == nil {
			return nil
		}
		id, _ := strings.CutPrefix(r.Reading.Source, quantityPrefix)
		if _, fixed := signal.Fixed(h.Signals[id].From); fixed {
			return refuse(true, "/reading/source", "a signal in exponent form, whose raw value would be 0 or the last one")
		}
		return fault.Values("reading/states", r.Reading.States, func(text string, _ uint16) error {
			return held("", r.Reading.Source, text)
		})
	})
}
