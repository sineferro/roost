// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/yamlfile"
)

// RecipeADC is an engine of the controller's analog-to-digital converter: Reference is the volts that the board has at the
// engine's pin for an external reference, where it has one there, and Channels the inputs that the board has a rail on.
// Engine is unnumbered where the file leaves it out, as a channel is, so that nobody drives the first by mistake.
type RecipeADC struct {
	Engine    int                `yaml:"engine"`
	Reference *float64           `yaml:"reference,omitempty"`
	Channels  []RecipeADCChannel `yaml:"channels"`
}

// RecipeADCChannel is an input of an engine: the signal whose volts are on the rail, and the part of them that the board's
// divider leaves at the pin, all of them where it is left out.
type RecipeADCChannel struct {
	Channel int      `yaml:"channel"`
	Signal  string   `yaml:"signal"`
	Ratio   *float64 `yaml:"ratio,omitempty"`
}

const (
	unnumbered   = -1
	maxEngine    = 1
	maxChannel   = 15
	maxOfTwo     = 7   // a converter of two engines has 8 inputs on each
	maxReference = 5.0 // volts, above any that a converter of a controller takes
)

// adc checks the analog inputs: each engine and channel once, and each number within what a board can have.
func (c emuCheck) adc(at string, r *Recipe) error {
	engines := map[int]bool{}
	last := maxChannel
	if slices.ContainsFunc(r.ADC, func(x RecipeADC) bool { return x.Engine == maxEngine }) {
		last = maxOfTwo
	}
	for i, x := range r.ADC {
		xat := fmt.Sprintf("%s/adc/%d", at, i)
		switch {
		case x.Engine < 0 || x.Engine > maxEngine || engines[x.Engine]:
			return c.bad(xat+"/engine", "an engine left out, outside 0 to 1 or in use")
		case x.Reference != nil && (*x.Reference <= 0 || *x.Reference > maxReference):
			return c.bad(xat+"/reference", "a reference that is not above 0 and within 5 volts")
		case len(x.Channels) == 0:
			return c.bad(xat+"/channels", "an engine without a channel")
		}
		engines[x.Engine] = true
		channels := map[int]bool{}
		for j, in := range x.Channels {
			iat := fmt.Sprintf("%s/channels/%d", xat, j)
			switch _, known := c.hw.Signals[in.Signal]; {
			case in.Channel < 0 || in.Channel > last || channels[in.Channel]:
				return c.bad(iat+"/channel", fmt.Sprintf("a channel left out, outside 0 to %d or in use", last))
			case !known:
				return c.ref(iat+"/signal", "a signal the hardware does not have")
			case in.Ratio != nil && (*in.Ratio <= 0 || *in.Ratio > 1):
				return c.bad(iat+"/ratio", "a divider's ratio that is not above 0 and up to 1")
			}
			channels[in.Channel] = true
		}
	}
	return nil
}

// unnumberedADC marks each engine and channel that doc leaves out, which are 0 as they are read.
func (e *Emulation) unnumberedADC(doc *yaml.Node) {
	recipes := yamlfile.Below(doc, "recipes")
	for i, r := range e.Recipes {
		adc := yamlfile.Below(recipes.Content[i], "adc")
		for j := range r.ADC {
			x := adc.Content[j]
			if yamlfile.Below(x, "engine") == nil {
				r.ADC[j].Engine = unnumbered
			}
			for k := range r.ADC[j].Channels {
				if yamlfile.Below(yamlfile.Below(x, "channels").Content[k], "channel") == nil {
					r.ADC[j].Channels[k].Channel = unnumbered
				}
			}
		}
	}
}
