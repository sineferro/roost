// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"slices"

	"github.com/sineferro/roost/yamlfile"
	"go.yaml.in/yaml/v3"
)

const maxEmulationFile = 1 << 20

// ParseEmulation reads one emulation file that stands alone, held to the rules of a tree's but for what only a tree can
// say: whether the levels, links, signals and parts it names are there, have their firmware and power, and are flashed by
// the controller. A file that a tree takes is read.
func ParseEmulation(data []byte) (*Emulation, error) {
	const name = "emulation.yaml"
	if len(data) > maxEmulationFile {
		return nil, refusal(name, ErrTooLarge, "")
	}
	var e Emulation
	if err := (&reader{}).document(name, "Emulation", data, &e); err != nil {
		return nil, err
	}
	t, h := standing(&e)
	if err := checkEmulation(name, "bmc", &e, t, h); err != nil {
		if e, ok := errors.AsType[*fileError](err); ok {
			err = e.lined(data)
		}
		return nil, err
	}
	return &e, nil
}

// standing is a topology and hardware that hold whatever e refers to: each part with its firmware and power, flashed by
// the controller.
func standing(e *Emulation) (*Topology, *Hardware) {
	t := &Topology{Controllers: map[string]Controller{}}
	h := &Hardware{Signals: map[string]Signal{}, Components: map[string]Component{}, Statechart: map[string]Chart{}}
	var levels, flashed []string
	part := func(of, firmware string) {
		c := h.Components[of]
		c.Firmware = append(c.Firmware, firmware)
		h.Components[of] = c
		h.Statechart[of] = Chart{Regions: []string{"power"}}
		flashed = append(flashed, of)
	}
	for _, r := range e.Recipes {
		levels = append(levels, r.Levels...)
		for _, l := range r.Links {
			t.Controllers[l.To] = Controller{}
		}
		for _, x := range r.I2C {
			h.Signals[x.Signal] = Signal{}
			for _, s := range x.Signals {
				h.Signals[s] = Signal{}
			}
			if x.Of != "" {
				part(x.Of, x.Firmware)
			}
			for _, g := range x.Registers {
				part(g.Of, g.Firmware)
			}
		}
		for _, x := range r.ADC {
			for _, in := range x.Channels {
				h.Signals[in.Signal] = Signal{}
			}
		}
		if r.ESPI != nil {
			if r.ESPI.Temperature != "" {
				h.Signals[r.ESPI.Temperature] = Signal{}
			}
			if f := r.ESPI.Flash; f != nil {
				part(f.Holds.Component, f.Holds.Firmware)
			}
		}
		for _, s := range r.Storage {
			if s.Holds != nil {
				part(s.Holds.Component, s.Holds.Firmware)
			}
		}
	}
	h.Wiring = map[string]Wiring{"bmc": {Flash: flashed}}
	slices.Sort(levels)
	bmc := t.Controllers["bmc"]
	bmc.Levels = slices.Compact(levels)
	t.Controllers["bmc"] = bmc
	return t, h
}

// MarshalYAML writes a recipe's lines in the order of LineKeys, which is the order a controller sets them in.
func (r Recipe) MarshalYAML() (any, error) {
	type plain Recipe
	var n yaml.Node
	if err := n.Encode(plain(r)); err != nil {
		return nil, err
	}
	if lines := yamlfile.Below(&n, "lines"); lines != nil {
		byName := map[string][]*yaml.Node{}
		for i := 0; i+1 < len(lines.Content); i += 2 {
			byName[lines.Content[i].Value] = lines.Content[i : i+2 : i+2]
		}
		var ordered []*yaml.Node
		for _, k := range r.LineKeys() {
			ordered = append(ordered, byName[k]...)
		}
		lines.Content = ordered
	}
	return &n, nil
}

// lineOrder notes the order the file gives each recipe's lines in.
func (e *Emulation) lineOrder(doc *yaml.Node) {
	recipes := yamlfile.Below(doc, "recipes")
	for i := range e.Recipes {
		lines := yamlfile.Below(recipes.Content[i], "lines")
		if lines == nil {
			continue
		}
		for name := range yamlfile.Pairs(lines) {
			e.Recipes[i].LineOrder = append(e.Recipes[i].LineOrder, name.Value)
		}
	}
}

// defaultReady is the readiness bound of each recipe that does not state one, and the port of each of its links that does
// not; a bound or a port stated as nothing is left to refuse.
func (e *Emulation) defaultReady(doc *yaml.Node) {
	recipes := yamlfile.Below(doc, "recipes")
	for i := range e.Recipes {
		if yamlfile.Below(recipes.Content[i], "ready", "within") == nil {
			e.Recipes[i].Ready.Within = defaultReady
		}
		if links := yamlfile.Below(recipes.Content[i], "links"); links != nil {
			for j := range e.Recipes[i].Links {
				if yamlfile.Below(links.Content[j], "port") == nil {
					e.Recipes[i].Links[j].Port = defaultLinkPort
				}
			}
		}
	}
}
