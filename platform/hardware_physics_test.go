// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/testkit"
)

// warmed is the base hardware with a board that a feed reaches by its supply, and with physics as its block.
func warmed(physics string) string {
	hw := base["hardware.yaml"]
	for _, add := range [][2]string{
		{"signals:\n", "  host.inlet: {from: 25, input: true}\n  gpu1.heat: {from: 40.0, kind: temperature}\n" +
			"  gpu1.count: {from: counter(1)}\n"},
		{"graph: {feed-a: [psu1]", ", psu1: [bios]"},
		{"sources: {feed-a: {external: true}", ", psu1: {}"},
	} {
		if !strings.Contains(hw, add[0]) {
			panic("warmed: the base has no " + add[0])
		}
		hw = strings.Replace(hw, add[0], add[0]+add[1], 1)
	}
	return hw + "physics:\n" + physics
}

const warm = `  from: invented
  air: {inlet: host.inlet}
  parts:
    gpu1: {idle: 70, stores: 900, toAir: 3, while: host.power, tells: {temperature: heat}}
  supplies:
    bios: {rated: 100, loss: [0, 0, 0]}
`

// throttled is a GPU whose cap falls with a limit of what its sensor reads, by 6 K of it, and a fan by a curve that waits.
var throttled = strings.NewReplacer("signals:\n", `signals:
  host.inlet: {from: 25, input: true}
  host.cap: {from: 700, input: true}
  host.fans: {from: "table(host.warmth, 30: 0.30, 60: 1.00)"}
  host.warmth: {from: "hysteresis(gpu1.temp0, 2)"}
  gpu1.load: {from: 0, input: true}
  gpu1.heat: {from: 40.0}
  gpu1.temp0: {from: "noise(gpu1.heat, 0.5)"}
  gpu1.cap: {from: "min(host.cap, gpu1.own)"}
  gpu1.own: {from: "past(gpu1.temp0.upper-critical, 400, 900)"}
  gpu2.load: {from: 0, input: true}
  gpu2.temp0: {from: 40.0}
  gpu2.cap: {from: "past(gpu2.temp0.upper-critical, 400, 700)"}
`, "  bridge1:", "  gpu2: {kind: gpu, firmware: [fw]}\n  fan1: {kind: fan}\n  bridge1:").Replace(base["hardware.yaml"]) +
	`limits: {gpu-hot: {of: "gpu{i}.temp0", from: published, upper-critical: 90, hysteresis: 12}}
physics:
  from: published
  air: {inlet: host.inlet}
  movers: {fan1: {turning: 40, speed: host.fans}}
  parts:
    gpu1: {idle: 70, busy: 700, load: load, cap: cap, stores: 900, within: 0.02, toAir: 9, tells: {temperature: heat}}
    gpu2: {idle: 70, busy: 700, load: load, cap: cap, stores: 900, within: 0.02, toAir: 9, tells: {temperature: temp0}}
`

// What a program that works by the physics would hold to a range, or see come and go for ever, is told of.
func TestPhysicsDoubts(t *testing.T) {
	narrow := func(part string) string {
		return "/limits/gpu-hot/hysteresis: is less than twice what the sensor of " + part + " drops by at once as the limit " +
			"lowers its cap, so that it is throttled again and again"
	}
	for _, c := range []struct{ name, old, now, says string }{
		{"wide enough", "", "", ""},
		{"a hysteresis below twice the drop", "hysteresis: 12", "hysteresis: 11.9", narrow("gpu1")},
		{"a sensor further from one of the two", "within: 0.02, toAir: 9, tells: {temperature: temp0}",
			"within: 0.021, toAir: 9, tells: {temperature: temp0}", narrow("gpu2")},
		{"a limit of another part", "past(gpu2.temp0.upper-critical, 400, 700)", "past(gpu1.temp0.upper-critical, 0, 700)",
			"/physics/parts/gpu2/cap: can be below idle, which no cap takes a part to"},
		{"a fan in percent", "30: 0.30, 60: 1.00", "30: 30, 60: 100",
			"/physics/movers/fan1/speed: can be outside of 0 to 1, to which a program holds it"},
		{"a fan that turns backwards", "30: 0.30", "30: -0.30",
			"/physics/movers/fan1/speed: can be outside of 0 to 1, to which a program holds it"},
		{"a load in percent", "gpu2.load: {from: 0,", "gpu2.load: {from: 50,",
			"/physics/parts/gpu2/load: can be outside of 0 to 1, to which a program holds it"},
		{"a cap in kW", "host.cap: {from: 700,", "host.cap: {from: 0.7,",
			"/physics/parts/gpu1/cap: can be below idle, which no cap takes a part to"},
		{"a noise as wide as the wait", "noise(gpu1.heat, 0.5)", "noise(gpu1.heat, 1)", ""},
		{"a noise that is wider than the wait", "noise(gpu1.heat, 0.5)", "noise(gpu1.heat, 1.1)",
			"/signals/host.warmth/from: waits for less than the noise of what it reads swings by, so that it comes and goes"},
	} {
		if !strings.Contains(throttled, c.old) {
			t.Fatalf("%s: no %q", c.name, c.old)
		}
		p := load(t, tree(map[string]string{"hardware.yaml": strings.Replace(throttled, c.old, c.now, 1)}), b1)
		got := p.Doubts(profile.Table{})
		if c.says == "" && len(got) != 0 || c.says != "" && !slices.Equal(got, []string{"hardware.yaml: " + c.says}) {
			t.Errorf("%s: the doubts are %q, want %q", c.name, got, c.says)
		}
	}
}

const empty = ": a value written empty where leaving it out is the default"

func TestPhysics(t *testing.T) {
	loaded, err := platform.LoadBundles(tree(map[string]string{"hardware.yaml": warmed(warm)}), []string{"b1", "b2"})
	testkit.Must(t, err)
	for _, p := range loaded {
		// The supply hangs on the feed through what feeds it.
		if d := p.Physics; d == nil || d.Parts[0].Tells["temperature"] != "gpu1.heat" || d.Feeds[0].Name != "feed-a" {
			t.Fatalf("a bundle has the physics %+v", d)
		}
		if got := p.Doubts(profile.Table{}); !slices.Contains(got, "hardware.yaml: /physics: every number is invented") {
			t.Errorf("the doubts are %q", got)
		}
	}
	if p := load(t, tree(nil), b1); p.Physics != nil {
		t.Errorf("a file with no block has %+v", p.Physics)
	}
	for _, c := range []struct {
		name, old, now string
		is             error
		says           string
	}{
		{"a number out of range", "toAir: 3", "toAir: -3", platform.ErrMalformed, "/parts/gpu1/toAir: not from 0 to 1e+09"},
		{"a name of nothing", "    gpu1: {", "    gpu9: {", platform.ErrReference, "/parts/gpu9: no component of the hardware"},
		{"a region that is no power", "while: host.power", "while: host.boot-progress", platform.ErrReference,
			"/parts/gpu1/while: a region that is the power of nothing the model holds"},
		{"a count", "idle: 70", "draw: count", platform.ErrMalformed,
			"/parts/gpu1/draw: a count or a number in exponent form, which cannot be read here"},
		{"a key that is none", "toAir: 3", "toair: 3", platform.ErrMalformed, ""},
		{"a block with nothing in it", "  supplies:\n", "  movers: {}\n  supplies:\n", platform.ErrMalformed,
			"/physics/movers" + empty},
		{"a signal of no name", "idle: 70,", `idle: 70, cap: "",`, platform.ErrMalformed, "/physics/parts/gpu1/cap" + empty},
		{"a loss of nothing", "[0, 0, 0]", "[]", platform.ErrMalformed, "/physics/supplies/bios/loss" + empty},
		{"a null", "toAir: 3", "toAir: null", platform.ErrMalformed, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := strings.Replace(warm, c.old, c.now, 1)
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": warmed(text)}), b1)
			if !errors.Is(err, c.is) || !strings.HasSuffix(err.Error(), c.says) || !strings.Contains(err.Error(), "line ") ||
				!strings.Contains(err.Error(), "/physics/") {
				t.Errorf("refused as %v, want %q", err, c.says)
			}
		})
	}
}
