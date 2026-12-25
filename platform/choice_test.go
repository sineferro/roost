// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

// choosing is the base hardware with choices given to its BIOS, and with keys of its host.
func choosing(choices, host string) string {
	hw := with("hardware.yaml", "bios: {kind: bios, firmware: [fw]}", "bios: {kind: bios, firmware: [fw], choices: "+choices+"}")
	if host != "" {
		hw = strings.Replace(hw, "wiring:\n", "hosts: {host: "+host+"}\nwiring:\n", 1)
	}
	return hw
}

const aMode = "{mode: {values: [Smart, Plain], realisedBy: [host-reset, host-reset, dc-cycle]}}"

func TestChoices(t *testing.T) {
	numbered := make([]string, 65)
	for i := range numbered {
		numbered[i] = strconv.Itoa(i + 1)
	}
	manyValues := strings.Join(numbered[:64], ", ")
	t.Run("the choices of a part are read as written", func(t *testing.T) {
		p := load(t, tree(map[string]string{"hardware.yaml": choosing("{mode: {values: [Smart, Plain], realisedBy: [host-reset, "+
			"dc-cycle]}, link: {values: ['false', 'true'], realisedBy: none}, port: {values: ["+manyValues+
			"], realisedBy: [ac-cycle, dc-cycle, host-reset, controller-reset]}}", "")}), b1)
		got := p.Hardware.Components["bios"].Choices
		want := map[string]platform.Choice{
			"mode": {Values: []string{"Smart", "Plain"}, RealisedBy: platform.ResetSteps{"host-reset", "dc-cycle"}},
			"link": {Values: []string{"false", "true"}, RealisedBy: platform.ResetSteps{"none"}},
			"port": {Values: numbered[:64], RealisedBy: platform.ResetSteps{"ac-cycle", "dc-cycle", "host-reset",
				"controller-reset"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("the choices are %+v, want %+v", got, want)
		}
	})
	t.Run("a choice holds a staged value where a reset realises it, and a count where several do", func(t *testing.T) {
		for _, c := range []struct {
			by   platform.ResetSteps
			want []string
		}{{platform.ResetSteps{"none"}, []string{"active"}}, {platform.ResetSteps{"dc-cycle"}, []string{"active", "pending"}},
			{platform.ResetSteps{"dc-cycle", "dc-cycle"}, []string{"active", "pending", "passed"}}} {
			var got []string
			for _, slot := range []string{"active", "pending", "applying", "passed"} {
				if (platform.Choice{RealisedBy: c.by}).Holds(slot) {
					got = append(got, slot)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("a choice realised by %v holds %v, want %v", c.by, got, c.want)
			}
		}
	})
	const at, words = "/components/bios/choices/", "a choice named as a word of the machine's own keys"
	const classes = "none of none, host-reset, dc-cycle, ac-cycle, controller-reset"
	for _, c := range []struct{ name, choices, at, why string }{
		{"a name that is none", "{a.b: {values: [a, b], realisedBy: none}}", "a.b: ", "a name that is not a plain name"},
		{"a name of a firmware of the part", "{fw: {values: [a, b], realisedBy: none}}", "fw: ", "a choice named as a firmware " +
			"kind of the part"},
		{"a name that is a word of a key", "{media: {values: [a, b], realisedBy: none}}", "media: ", words},
		{"one value", "{m: {values: [a], realisedBy: none}}", "m/values: ", "fewer than 2 values, or more than 64"},
		{"more values than the bound", "{m: {values: [" + manyValues + ", 65], realisedBy: none}}", "m/values: ",
			"fewer than 2 values, or more than 64"},
		{"a value twice", "{m: {values: [a, b, a], realisedBy: none}}", "m/values/2: ", "given twice"},
		{"an empty value", "{m: {values: [a, ''], realisedBy: none}}", "m/values/1: ", "empty, or over 512 bytes"},
		{"no reset", "{m: {values: [a, b]}}", "m/realisedBy: ", "no reset, or more than 4"},
		{"an empty list of resets", "{m: {values: [a, b], realisedBy: []}}", "m/realisedBy: ", "no reset, or more than 4"},
		{"more resets than the bound", "{m: {values: [a, b], realisedBy: [dc-cycle, dc-cycle, dc-cycle, dc-cycle, dc-cycle]}}",
			"m/realisedBy: ", "no reset, or more than 4"},
		{"a reset that is none", "{m: {values: [a, b], realisedBy: [dc-cycle, reseat]}}", "m/realisedBy/1: ", classes},
		{"none beside a reset", "{m: {values: [a, b], realisedBy: [dc-cycle, none]}}", "m/realisedBy/1: ",
			"none, beside other resets"},
	} {
		t.Run(c.name+" is refused", func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(c.choices, "")}), b1)
			if !errors.Is(err, platform.ErrMalformed) || !strings.HasSuffix(err.Error(), ": "+at+c.at+c.why) {
				t.Errorf("Load = %v\nwant malformed at %s%s%s", err, at, c.at, c.why)
			}
		})
	}
	t.Run("more choices of a part than the bound are refused", func(t *testing.T) {
		var many []string
		for i := range 65 {
			many = append(many, fmt.Sprintf("c%d: {values: [a, b], realisedBy: none}", i))
		}
		for n, want := range map[int]error{64: nil, 65: platform.ErrMalformed} {
			if _, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing("{"+strings.Join(many[:n], ", ")+"}",
				"")}), b1); !errors.Is(err, want) {
				t.Errorf("%d choices: Load = %v, want %v", n, err, want)
			}
		}
	})
	t.Run("resets that are no word and no list of several are refused", func(t *testing.T) {
		for by, want := range map[string]error{"{dc-cycle: 2}": platform.ErrMalformed, "[dc-cycle]": platform.ErrMalformed,
			"dc-cycle": nil, "[dc-cycle, dc-cycle]": nil} {
			if _, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(
				"{m: {values: [a, b], realisedBy: "+by+"}}", "")}), b1); !errors.Is(err, want) {
				t.Errorf("realised by %s: Load = %v, want %v", by, err, want)
			}
		}
	})
	t.Run("a controller's reset realises no choice of a part that no controller flashes", func(t *testing.T) {
		for flash, at := range map[string]string{"flash: [bios, baseboard, ": "", "flash: [bios, ": "/realisedBy/1: "} {
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": strings.NewReplacer("baseboard: {kind: board}",
				"baseboard: {kind: board, choices: {m: {values: [a, b], realisedBy: [ac-cycle, controller-reset]}}}",
				"flash: [bios, ", flash).Replace(base["hardware.yaml"])}), b1)
			where := ": /components/baseboard/choices/m" + at + "a controller's reset of a part that no controller flashes"
			if (at == "") != (err == nil) || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
				!strings.HasSuffix(err.Error(), where)) {
				t.Errorf("with %s: Load = %v, want it refused at %q", flash, err, at)
			}
		}
	})
	t.Run("a controller's reset reaches a part it flashes for its choices alone", func(t *testing.T) {
		for board, want := range map[string]bool{"{kind: board, choices: " + aMode + "}": true, "{kind: board}": false} {
			h := load(t, tree(map[string]string{"hardware.yaml": strings.NewReplacer("baseboard: {kind: board}",
				"baseboard: "+board, "flash: [bios, ", "flash: [bios, baseboard, ").Replace(base["hardware.yaml"])}), b1).Hardware
			if got := slices.Contains(h.Through("baseboard"), "controller-reset"); got != want {
				t.Errorf("a board of %s goes through its controller's reset: %v, want %v", board, got, want)
			}
		}
	})
}

func TestStartsWhile(t *testing.T) {
	loaded := func(host string) (*platform.Platform, error) {
		return platform.Load(tree(map[string]string{"hardware.yaml": choosing(aMode, host)}), b1)
	}
	for key, word := range map[string]string{"bios.mode.active": "Plain", "q:gpu1.temp": "40",
		"psu1.fw.active": "1.0", "psu1.fw.pending": "1.0"} {
		p, err := loaded(fmt.Sprintf("{startsWhile: 'mirror(%s) != %s'}", key, word))
		if err != nil {
			t.Errorf("a host that runs by %s: %v", key, err)
			continue
		}
		r, err := p.Hardware.Rules()
		want := map[string]platform.Guard{"host": {Key: statekey.Key(key), Word: word}}
		if err != nil || !maps.Equal(r.Starts, want) {
			t.Errorf("a host that runs by %s: %+v, %v, want %+v", key, r.Starts, err, want)
		}
	}
	const noKey, noForm = "a key at which the machine holds nothing",
		"a guard of another form than mirror, of a key, equal or not to a word"
	for _, c := range []struct {
		text, why string
		kind      error
	}{
		{"bios.mode.active != Plain", noForm, platform.ErrMalformed},
		{"mirror(bios.mode.active) != Other", "a value that the choice does not have", platform.ErrMalformed},
		{"mirror(bios.other.active) != Plain", noKey, platform.ErrReference},
		{"mirror(psu1.mode.active) != Plain", noKey, platform.ErrReference},
		{"mirror(bios.mode.applying) != Plain", noKey, platform.ErrReference},
		{"mirror(bios.fw.passed) != 1", noKey, platform.ErrReference},
		{"mirror(bios.mode.pending) != Plain", "what waits of a choice", platform.ErrMalformed},
		{"mirror(bios.mode.passed) != 2", "what waits of a choice", platform.ErrMalformed},
		{"mirror(host.halted) != bios.mode.active", "the computer's own halt", platform.ErrMalformed},
	} {
		if _, err := loaded("{startsWhile: '" + c.text + "'}"); !errors.Is(err, c.kind) || !strings.HasSuffix(err.Error(),
			": /hosts/host/startsWhile: "+c.why) {
			t.Errorf("a host that runs while %s: Load = %v, want %v: %s", c.text, err, c.kind, c.why)
		}
	}
	for host, at := range map[string]string{"{startsWhile: ''}": "startsWhile", "{resetWhenOff: ''}": "resetWhenOff"} {
		_, err := loaded(host)
		if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), "/hosts/host/"+at+": ") {
			t.Errorf("a host with %s: Load = %v, want it refused there", host, err)
		}
	}
	const hosts = "hosts: {arm: {startsWhile: 'mirror(host.halted) != bios.mode.active'}, " +
		"host: {startsWhile: 'mirror(bios.mode.active) != Plain'}}\n"
	hw := strings.NewReplacer("computers:\n", "computers:\n  arm: {}\n", "statechart:\n",
		"statechart:\n  arm: {regions: [power]}\n", "wiring:\n", hosts+"wiring:\n").Replace(choosing(aMode, ""))
	if _, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1); err != nil {
		t.Errorf("a host that runs by another computer's halt: Load = %v", err)
	}
}

// A chart's guard reads what waits of a choice, and why a computer halted, which is held only where a host states what it
// runs while.
func TestChartGuards(t *testing.T) {
	const runs = "{startsWhile: 'mirror(bios.mode.active) != Plain'}"
	for _, c := range []struct {
		guard, host string
		want        error
	}{
		{"mirror(host.halted) == bios.mode.active", runs, nil},
		{"mirror(host.halted) == bios.mode.active", "{}", platform.ErrReference},
		{"mirror(bios.mode.pending) == Plain", "{}", nil},
		{"mirror(bios.mode.pending) == Other", "{}", platform.ErrMalformed},
		{"mirror(bios.mode.passed) == 2", "{}", nil},
	} {
		hw := strings.Replace(choosing(aMode, c.host), "mirror(node.power) == main", c.guard, 1)
		if _, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1); !errors.Is(err, c.want) {
			t.Errorf("a guard %s, of a host of %s: Load = %v, want %v", c.guard, c.host, err, c.want)
		}
	}
}

// A choice may have the name of a region of its part, whose words are not the choice's values.
func TestGuardOfNamesake(t *testing.T) {
	for guard, want := range map[string]error{"mirror(bios.link-width) == 8": nil,
		"mirror(bios.link-width.active) == 8": platform.ErrMalformed} {
		hw := strings.NewReplacer("mirror(node.power) == main", guard, "wiring:\n", "links: {bios: {width: 16}}\nwiring:\n").
			Replace(choosing(strings.Replace(aMode, "mode", "link-width", 1), ""))
		if _, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1); !errors.Is(err, want) {
			t.Errorf("a guard %s: Load = %v, want %v", guard, err, want)
		}
	}
}

func TestResetWhenOff(t *testing.T) {
	for word, want := range map[string]error{"start": nil, "stay": platform.ErrMalformed} {
		p, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(aMode, "{resetWhenOff: "+word+"}")}), b1)
		if !errors.Is(err, want) || err == nil && p.Hardware.Hosts["host"].ResetWhenOff != platform.ResetStarts {
			t.Errorf("resetWhenOff: %s: Load = %v, want %v", word, err, want)
		}
	}
}

func TestChoicePlaces(t *testing.T) {
	const action = "{choice: bios.mode, at: '{system}/Oem/Acme/Actions/Mode.Set#/Mode'}"
	const property = "{choice: bios.mode, at: '{manager}/Oem/Acme#/Mode', pending: '{manager}/Oem/Acme#/Next'}"
	many := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("{choice: bios.mode, at: '{system}#/M%d'}", i))
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		name, places string
		want         error
	}{
		{"an action and a property", action + ", " + property, nil},
		{"at the bound", many(64), nil},
		{"past the bound", many(65), platform.ErrMalformed},
		{"none", "", platform.ErrMalformed},
		{"one place twice", action + ", " + action, platform.ErrMalformed},
		{"no place", "{choice: bios.mode}", platform.ErrMalformed},
		{"a path that is no resource's", "{choice: bios.mode, at: 'x#/Mode'}", platform.ErrMalformed},
		{"a place with no pointer", "{choice: bios.mode, at: '{system}'}", platform.ErrMalformed},
		{"an annotation", "{choice: bios.mode, at: '{system}#/Mode@Redfish.X'}", platform.ErrMalformed},
		{"a place that shows it that is none", "{choice: bios.mode, at: '{system}#/M', pending: '{system}#'}",
			platform.ErrMalformed},
		{"no choice", "{at: '{system}#/M'}", platform.ErrReference},
		{"a firmware", "{choice: bios.fw, at: '{system}#/M'}", platform.ErrReference},
		{"a choice that the part lacks", "{choice: bios.other, at: '{system}#/M'}", platform.ErrReference},
		{"a choice of a part that the controller does not flash", "{choice: gpu1.mode, at: '{system}#/M'}",
			platform.ErrReference},
	} {
		t.Run(c.name, func(t *testing.T) {
			hw := strings.Replace(choosing(aMode, ""),
				"board: baseboard, firmware: [fw]", "board: baseboard, firmware: [fw], choices: "+aMode, 1)
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": hw,
				bmcSet: bmcWith("{choices: {places: [" + c.places + "]}}")}), b1)
			if !errors.Is(err, c.want) {
				t.Fatalf("Load = %v, want %v", err, c.want)
			}
			if err == nil {
				if got := p.Sets["bmc"].Capabilities.Choices.Places; len(got) != strings.Count(c.places, "choice:") ||
					got[0].Choice != "bios.mode" || !strings.HasPrefix(got[0].At, "{system}") {
					t.Errorf("read %+v, want every place", got)
				}
			}
		})
	}
	t.Run("a place that shows the staged value of a choice that has none is refused", func(t *testing.T) {
		live := "{live: {values: [a, b], realisedBy: none}}"
		for pending, want := range map[string]error{"": nil, ", pending: '{system}#/N'": platform.ErrReference} {
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(live, ""), bmcSet: bmcWith(
				"{choices: {places: [{choice: bios.live, at: '{system}#/M'" + pending + "}]}}")}), b1)
			if !errors.Is(err, want) {
				t.Errorf("with %q: Load = %v, want %v", pending, err, want)
			}
		}
	})
}

func TestStatedWords(t *testing.T) {
	for _, c := range []struct {
		name, source, words string
		ok                  bool
	}{
		{"a word of a computer's power", "host.power", "{off: Paused}", true},
		{"every word of a part's health", "psu1.health", "{ok: Fine, warning: Poor, critical: Bad}", true},
		{"two words exchanged", "host.power", "{on: 'Off', off: 'On'}", true},
		{"none", "host.power", "{}", false},
		{"a word that the source never holds", "host.power", "{paused: Paused}", false},
		{"a word of a source that has no list of them", "bios.fw.active", "{a: b}", false},
		{"values of a choice", "bios.mode.active", "{Smart: Enabled, Plain: Disabled}", true},
		{"one value of what is staged of a choice", "bios.mode.pending", "{Plain: Off}", true},
		{"a value that the choice does not have", "bios.mode.active", "{Other: Enabled}", false},
		{"the text of a choice's other value", "bios.mode.active", "{Smart: Plain}", false},
		{"the resets of a choice", "bios.mode.passed", "{'1': One}", false},
		{"an empty word", "host.power", "{off: ''}", false},
		{"one word for two", "host.power", "{off: Idle, on: Idle}", false},
		{"the word that another state is shown as", "host.power", "{off: 'On'}", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(aMode, ""), bmcSet: base[bmcSet] +
				"  - {at: '/redfish/v1/Systems/1#/PowerState', source: " + c.source + ", words: " + c.words + "}\n"}), b1)
			if c.ok != (err == nil) || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
				!strings.Contains(err.Error(), "/stated/1/words")) {
				t.Fatalf("Load = %v, want it taken: %v", err, c.ok)
			}
			if c.source == "bios.fw.active" && !strings.HasSuffix(err.Error(), "words of a source that has no list of them") {
				t.Errorf("Load = %v, want it to say that the source has no list of words", err)
			}
			if err == nil && len(p.Sets["bmc"].Stated[1].Words) != strings.Count(c.words, ":") {
				t.Errorf("read %v, want the words", p.Sets["bmc"].Stated[1].Words)
			}
		})
	}
}

func TestStatedWhile(t *testing.T) {
	const words = "words: {Smart: Enabled, Plain: Disabled}, "
	const noText = "a text that the row shows of no word of its source"
	holds := platform.Guard{Key: "bios.mode.active", Equal: true, Word: "Smart"}
	for _, c := range []struct {
		name, source, keys, at, why string
		kind                        error
	}{
		{"a choice's own text", "bios.mode.active", "while: 'mirror(bios.mode.active) == Smart', else: Plain", "", "", nil},
		{"a word of the row's", "bios.mode.active", words + "while: 'mirror(bios.mode.active) == Smart', else: Disabled", "", "",
			nil},
		{"a word that the row's stands in place of", "bios.mode.active",
			words + "while: 'mirror(bios.mode.active) == Smart', else: Plain", "/else: ", noText, platform.ErrMalformed},
		{"no text", "bios.mode.active", "while: 'mirror(bios.mode.active) == Smart'", "/else: ", noText, platform.ErrMalformed},
		{"a source with no list of words", "bios.fw.active", "while: 'mirror(bios.mode.active) == Smart', else: '1'", "/else: ",
			noText, platform.ErrMalformed},
		{"no guard", "bios.mode.active", "else: Plain", "/while: ", "left out beside else", platform.ErrMalformed},
		{"a guard that is none", "bios.mode.active", "while: Smart, else: Plain", "/while: ",
			"a guard of another form than mirror, of a key, equal or not to a word", platform.ErrMalformed},
		{"a guard of nothing", "bios.mode.active", "while: 'mirror(bios.other.active) == Smart', else: Plain", "/while: ",
			"a key at which the machine holds nothing", platform.ErrReference},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": choosing(aMode, ""), bmcSet: base[bmcSet] +
				"  - {at: '/redfish/v1/Systems/1#/PowerState', source: " + c.source + ", " + c.keys + "}\n"}), b1)
			if !errors.Is(err, c.kind) || err != nil && !strings.HasSuffix(err.Error(), "/stated/1"+c.at+c.why) {
				t.Fatalf("Load = %v, want %v: %s%s", err, c.kind, c.at, c.why)
			}
			if err == nil && (p.Sets["bmc"].Stated[1].Guard != holds || p.Sets["bmc"].Stated[1].Else == "") {
				t.Errorf("read %+v, want the row held to %+v", p.Sets["bmc"].Stated[1], holds)
			}
		})
	}
}

// FuzzChoices holds what a hardware file says of choices to fixed words: whatever it says, the tree loads, or it is refused in
// words that quote nothing of the file but the name it is at.
func FuzzChoices(f *testing.F) {
	f.Add("mode", "Plain", "host-reset,host-reset,dc-cycle", "mirror(bios.mode.active) != Plain")
	f.Add("m", "", "none", "mirror(bios.m.passed) == 1")
	f.Add("m", "Plain", "dc-cycle,", "mirror(host.halted) == bios.m.active")
	f.Add("fw", "Smart", "none,reseat", "mirror(bios.fw.passed) == 1")
	f.Add("a.b", "b", "", "")
	f.Fuzz(func(t *testing.T, name, second, by, runs string) {
		if strings.Contains(name, ": ") || strings.Contains(name, "\n") {
			t.Skip("a name with which a place is not told apart from the cause")
		}
		text := func(v any) string {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		steps := text(by)
		if strings.Contains(by, ",") {
			steps = text(strings.Split(by, ","))
		}
		loadedOrRefused(t, choosing("{"+text(name)+": {values: [Smart, "+text(second)+"], realisedBy: "+steps+"}}",
			"{startsWhile: "+text(runs)+"}"))
	})
}
