// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/platform"
)

// emuADC is the rich file with the analog inputs that keys say.
func emuADC(keys string) func(string) string {
	return emuSub("    kcs: 3\n", "    adc: ["+keys+"]\n    kcs: 3\n")
}

func TestEmulationADC(t *testing.T) {
	const input = "{channel: 2, signal: gpu1.temp, ratio: 0.25}"
	const wired = "{engine: 1, reference: 1.8, channels: [" + input + ", {channel: 7, signal: gpu1.temp}]}"
	want := []platform.RecipeADC{{Engine: 1, Reference: new(1.8), Channels: []platform.RecipeADCChannel{
		{Channel: 2, Signal: "gpu1.temp", Ratio: new(0.25)}, {Channel: 7, Signal: "gpu1.temp"}}}}
	t.Run("the inputs are those of the file, and read back as written", func(t *testing.T) {
		r, ok := load(t, emuTree(map[string]string{emuBMC: emuADC(wired)(emuRich)}), b1).Emulation["bmc"].For("STD-1.0.1")
		if !ok || !reflect.DeepEqual(r.ADC, want) {
			t.Fatalf("the inputs are %+v, want %+v", r.ADC, want)
		}
		out, err := yaml.Marshal(platform.Emulation{Header: platform.Header{APIVersion: "roost/v1", Kind: "Emulation"},
			Recipes: []platform.Recipe{*r}})
		if err != nil {
			t.Fatal(err)
		}
		back, err := platform.ParseEmulation(out)
		if err != nil || !reflect.DeepEqual(back.Recipes[0].ADC, want) {
			t.Errorf("%v\n%s", err, out)
		}
	})
	t.Run("both engines, and the least and the most of each key", func(t *testing.T) {
		load(t, emuTree(map[string]string{emuBMC: emuADC("{engine: 0, reference: 5, channels: [{channel: 0, signal: gpu1.temp, " +
			"ratio: 1}]}, {engine: 1, reference: 0.1, channels: [" + input + "]}")(emuRich)}), b1)
	})
	t.Run("the last input of a converter of one engine", func(t *testing.T) {
		last := emuADC("{engine: 0, channels: [{channel: 15, signal: gpu1.temp}]}")
		load(t, emuTree(map[string]string{emuBMC: last(emuRich)}), b1)
	})
	t.Run("a file alone names a signal that only a tree has", func(t *testing.T) {
		if _, err := platform.ParseEmulation([]byte(emuADC("{engine: 0, channels: [{channel: 0, signal: board.p5v}]}")(
			emuRich))); err != nil {
			t.Error(err)
		}
	})
	const first = "/recipes/0/adc/0"
	keyed := func(from, to string) func(string) string { return emuADC(emuSub(from, to)(wired)) }
	for _, row := range []emuRow{
		{"an engine past the last", keyed("engine: 1", "engine: 2"), platform.ErrMalformed, first + "/engine", ""},
		{"an engine below the first", keyed("engine: 1", "engine: -1"), platform.ErrMalformed, first + "/engine", ""},
		{"an engine twice", emuADC(wired + ", " + wired), platform.ErrMalformed, "/recipes/0/adc/1/engine", ""},
		{"an engine with no channel", emuADC("{engine: 0}"), platform.ErrMalformed, first + "/channels", ""},
		{"a reference of nothing", keyed("1.8", "0"), platform.ErrMalformed, first + "/reference", ""},
		{"a reference past the bound", keyed("1.8", "5.1"), platform.ErrMalformed, first + "/reference", "5.1"},
		{"a reference that is no number", keyed("1.8", ".nan"), platform.ErrMalformed, first + "/reference", ""},
		{"a channel past the last", keyed("channel: 7", "channel: 8"), platform.ErrMalformed,
			first + "/channels/1/channel", ""},
		{"a channel past the last of the first of two engines",
			emuADC("{engine: 0, channels: [{channel: 8, signal: gpu1.temp}]}, " + wired),
			platform.ErrMalformed, first + "/channels/0/channel", ""},
		{"a channel past the last of one engine", emuADC("{engine: 0, channels: [{channel: 16, signal: gpu1.temp}]}"),
			platform.ErrMalformed, first + "/channels/0/channel", ""},
		{"an engine left out", keyed("engine: 1, ", ""), platform.ErrMalformed, first + "/engine", ""},
		{"a channel left out", keyed("channel: 2, ", ""), platform.ErrMalformed, first + "/channels/0/channel", ""},
		{"a channel below the first", keyed("channel: 2", "channel: -1"), platform.ErrMalformed,
			first + "/channels/0/channel", ""},
		{"a channel twice", keyed("channel: 7", "channel: 2"), platform.ErrMalformed, first + "/channels/1/channel", ""},
		{"a divider that lets nothing through", keyed("0.25", "0"), platform.ErrMalformed, first + "/channels/0/ratio", ""},
		{"a divider that raises", keyed("0.25", "1.01"), platform.ErrMalformed, first + "/channels/0/ratio", "1.01"},
		{"a divider that is no number", keyed("0.25", ".nan"), platform.ErrMalformed, first + "/channels/0/ratio", ""},
		{"a signal the hardware does not have", keyed("signal: gpu1.temp, ratio", "signal: gpu1.nope, ratio"),
			platform.ErrReference, first + "/channels/0/signal", "gpu1.nope"},
		{"a channel without its signal", emuADC("{engine: 0, channels: [{channel: 1}]}"), platform.ErrReference,
			first + "/channels/0/signal", ""},
		{"a key it has not", keyed("reference", "volts"), platform.ErrMalformed, first + "/volts", "volts"},
	} {
		t.Run(row.name+" is refused", func(t *testing.T) { emuRefused(t, row, "") })
	}
}
