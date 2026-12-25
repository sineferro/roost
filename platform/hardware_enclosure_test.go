// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// enclosed is the base hardware with an output that takes a load from outside, a card with a mode, a leak detector and a flow
// sensor, and with enclosure as its block.
func enclosed(enclosure string) string {
	hw := base["hardware.yaml"]
	for _, add := range [][2]string{
		{"components:\n", "  output: {kind: output}\n  leak1: {kind: detector}\n  leak2: {kind: detector}\n" +
			"  flow1: {kind: sensor}\n" +
			"  card: {kind: card, choices: {mode: {values: [Smart, Plain mode], realisedBy: host-reset}}}\n"},
		{"signals:\n", "  output.load: {from: 0, input: true}\n  output.draw: {from: \"sum(output.load, 50)\"}\n" +
			"  output.energy: {from: counter(1)}\n  output.tiny: {from: 1.5e-9}\n"},
		{"statechart:\n", "  output: {regions: [power, boot-progress]}\n"},
	} {
		hw = strings.Replace(hw, add[0], add[0]+add[1], 1)
	}
	return hw + "enclosure: " + enclosure + "\n"
}

func TestEnclosure(t *testing.T) {
	for _, c := range []struct {
		name, block string
		want        platform.Enclosure
	}{
		{"all of it", "{powered: {output.power: on, node.power: main}, load: output.draw, delivers: {output.power: on, " +
			"psu1.health: ok}, share: output.load, leaks: [leak1, leak2], flows: [flow1]}", platform.Enclosure{
			Powered: map[string]string{"output.power": "on", "node.power": "main"}, Load: "output.draw",
			Delivers: map[string]string{"output.power": "on", "psu1.health": "ok"}, Share: "output.load",
			Leaks: []string{"leak1", "leak2"}, Flows: []string{"flow1"}}},
		{"one key, and nothing of the others", "{flows: [flow1]}", platform.Enclosure{Flows: []string{"flow1"}}},
		{"a value of a choice that no guard can spell", "{powered: {card.mode.active: Plain mode}}",
			platform.Enclosure{Powered: map[string]string{"card.mode.active": "Plain mode"}}},
		{"an input that is all it draws", "{load: output.load}", platform.Enclosure{Load: "output.load"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := load(t, tree(map[string]string{"hardware.yaml": enclosed(c.block)}), b1)
			if got := p.Hardware.Enclosure; got == nil || !reflect.DeepEqual(*got, c.want) {
				t.Errorf("read %+v, want %+v", got, c.want)
			}
		})
	}
	t.Run("a file without the block says nothing", func(t *testing.T) {
		if got := load(t, tree(nil), b1).Hardware.Enclosure; got != nil {
			t.Errorf("read %+v, want none", got)
		}
	})
}

func TestEnclosureRefused(t *testing.T) {
	const none, noKey = "nothing given, which leaving it out says", "a key at which the machine holds nothing"
	const open = "a key with no list of the texts it can have, or what waits of a choice"
	const noPart, noSignal = "a part that the hardware does not have", "a name of no signal"
	const null, empty = "a null, which would read as left out", "a value written empty where leaving it out is the default"
	const powers = "none of off, powering-on, on, powering-off"
	reference := map[string]bool{noKey: true, noPart: true, noSignal: true}
	for _, c := range []struct{ name, block, at, why string }{
		{"an empty block", "{}", "", none},
		{"a block that is null", "", "", null},
		{"no key that says it has power", "{powered: {}}", "/powered", none},
		{"no key that says it delivers", "{delivers: {}}", "/delivers", none},
		{"no detector", "{leaks: []}", "/leaks", none},
		{"no sensor", "{leaks: [leak1], flows: []}", "/flows", none},
		{"a null for what a key says", "{powered: {output.power: null}}", "/powered/output.power", null},
		{"a null for a load", "{load: null}", "/load", null},
		{"a load written empty", `{load: ""}`, "/load", empty},
		{"a share written empty", `{share: ""}`, "/share", empty},
		{"a key of a part that is none", "{powered: {other.power: on}}", "/powered/other.power", noKey},
		{"a key of a part with no power of its own", "{delivers: {psu1.power: on}}", "/delivers/psu1.power", noKey},
		{"a text that is no key", "{powered: {output: on}}", "/powered/output", noKey},
		{"a word that a surface shows", "{powered: {output.power: On}}", "/powered/output.power", powers},
		{"a text that the key never has", "{delivers: {output.power: main}}", "/delivers/output.power", powers},
		{"a value that the choice does not have", "{powered: {card.mode.active: Other}}", "/powered/card.mode.active",
			"a value that the choice does not have"},
		{"what waits of a choice", "{powered: {card.mode.pending: Smart}}", "/powered/card.mode.pending", open},
		{"a reading", "{powered: {q:output.draw: 50}}", "/powered/q:output.draw", open},
		{"a firmware", "{powered: {bios.fw.active: 0.0a}}", "/powered/bios.fw.active", open},
		{"a boot progress", "{delivers: {output.boot-progress: Up}}", "/delivers/output.boot-progress", open},
		{"a load that is no signal", "{load: output.other}", "/load", noSignal},
		{"a load by its machine key", "{load: q:output.draw}", "/load", noSignal},
		{"a load that is a count", "{load: output.energy}", "/load", "a count or a number in exponent form, which is no draw"},
		{"a load in exponent form", "{load: output.tiny}", "/load", "a count or a number in exponent form, which is no draw"},
		{"a share that is no signal", "{share: output.other}", "/share", noSignal},
		{"a share that the machine works out", "{share: output.draw}", "/share", "a signal that is no input"},
		{"a detector that is none", "{leaks: [leak1, leak3]}", "/leaks/1", noPart},
		{"a detector that is a computer", "{leaks: [host]}", "/leaks/0", noPart},
		{"detectors by a pattern", `{leaks: ["leak*"]}`, "/leaks/0", noPart},
		{"a sensor that is none", "{flows: [flow2]}", "/flows/0", noPart},
		{"a detector given twice", "{leaks: [leak1, leak2, leak1]}", "/leaks/2", "given twice"},
		{"a sensor given twice", "{flows: [flow1, flow1]}", "/flows/1", "given twice"},
		{"a part that is both", "{leaks: [leak1, flow1], flows: [flow1]}", "/flows/0", "given twice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": enclosed(c.block)}), b1)
			kind := platform.ErrMalformed
			if reference[c.why] {
				kind = platform.ErrReference
			}
			if !errors.Is(err, kind) || !strings.HasSuffix(err.Error(), ": /enclosure"+c.at+": "+c.why) {
				t.Errorf("Load = %v\nwant %v at /enclosure%s: %s", err, kind, c.at, c.why)
			}
		})
	}
}

// FuzzEnclosure holds what a hardware file says of its enclosure to fixed words: whatever it says, the tree loads, or it is
// refused in words that quote nothing of the file.
func FuzzEnclosure(f *testing.F) {
	f.Add("output.power", "on", "output.draw", "output.load", "leak1", "flow1")
	f.Add("card.mode.active", "Plain mode", "output.energy", "output.draw", "leak1", "leak1")
	f.Add("q:output.draw", "50", "output.tiny", "", "leak*", "host")
	f.Add("node.power", "Main", "q:output.draw", "a/b~", "", "x: y")
	f.Fuzz(func(t *testing.T, key, text, draw, share, leak, flow string) {
		loadedOrRefused(t, enclosed(fmt.Sprintf("{powered: {%q: %q}, load: %q, delivers: {%[1]q: %[2]q}, share: %q, "+
			"leaks: [%q], flows: [%q]}", key, text, draw, share, leak, flow)))
	})
}
