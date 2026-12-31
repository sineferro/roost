// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	machineRef = "captures: [{machine: bmc-1, on: [sw1], levels: {rly: REL-1.0}}]"
	dupDefect  = "{path: /redfish/v1/Oem/Dup, breaks: duplicate-name}"
	badDefect  = "{path: /redfish/v1/Oem/Bad, breaks: invalid-text}"
)

func TestCaptureSets(t *testing.T) {
	unselected := "controllers/bmc/STD-1.0.3.yaml"
	got, err := platform.CaptureSets(tree(map[string]string{unselected: base[bmcSet], bmc8Set: base[rly2Set]}))
	if want := []string{"bmc/STD-1.0.1", "bmc/STD-1.0.3"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("CaptureSets = %q, %v; want %q: the sets that list captures, one no bundle selects too", got, err, want)
	}
	_, err = platform.CaptureSets(tree(map[string]string{unselected: "apiVersion: roost/v1\nkind: ControllerSet\nnone: 1\n"}))
	if !errors.Is(err, platform.ErrMalformed) {
		t.Errorf("a set file no bundle selects that does not read: CaptureSets = %v, want ErrMalformed", err)
	}
}

// A capture a set lists names a machine or a sanitized capture, and may declare the defects it holds.
func TestCapture(t *testing.T) {
	loaded := func(ref string) (*platform.Platform, error) {
		return platform.Load(tree(edit(bmcSet, machineRef, "captures: ["+ref+"]")), b1)
	}
	for _, c := range []struct {
		name, ref string
		want      platform.Capture
	}{
		{"a machine alone", "{machine: bmc-1}", platform.Capture{Machine: "bmc-1"}},
		{"a sanitized capture alone", "{sanitized: bmc-1.cap_2}", platform.Capture{Sanitized: "bmc-1.cap_2"}},
		{"a sanitized capture with levels", "{sanitized: cap, levels: {rly: REL-1.0}}",
			platform.Capture{Sanitized: "cap", Levels: map[string]string{"rly": "REL-1.0"}}},
		{"a machine with its switches and a defect", "{machine: bmc-1, on: [sw1], defects: [" + dupDefect + "]}",
			platform.Capture{Machine: "bmc-1", On: []string{"sw1"},
				Defects: []platform.Defect{{Path: "/redfish/v1/Oem/Dup", Breaks: jsondoc.DuplicateName}}}},
		{"a sanitized capture with two defects", "{sanitized: cap, defects: [" + dupDefect + ", " + badDefect + "]}",
			platform.Capture{Sanitized: "cap", Defects: []platform.Defect{
				{Path: "/redfish/v1/Oem/Dup", Breaks: jsondoc.DuplicateName},
				{Path: "/redfish/v1/Oem/Bad", Breaks: jsondoc.InvalidText}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := loaded(c.ref)
			if err != nil {
				t.Fatalf("Load = %v", err)
			}
			if got := p.Sets["bmc"].Primary(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("reference = %+v, want %+v", got, c.want)
			}
		})
	}
	for _, c := range []struct {
		name, ref string
		want      error
	}{
		{"a machine and a sanitized capture", "{machine: bmc-1, sanitized: cap}", platform.ErrMalformed},
		{"neither", "{levels: {rly: REL-1.0}}", platform.ErrMalformed},
		{"switches with a sanitized capture", "{sanitized: cap, on: [sw1]}", platform.ErrMalformed},
		{"a host power of a machine", "{machine: bmc-1, hostPower: off}", platform.ErrMalformed},
		{"a sanitized capture that is not an id", "{sanitized: ../secret}", platform.ErrMalformed},
		{"a sanitized capture of a level the controller lacks", "{sanitized: cap, levels: {rly: REL-0.9}}",
			platform.ErrReference},
		{"a defect of a word outside the vocabulary", "{sanitized: cap, defects: [" +
			"{path: /redfish/v1/Oem/Dup, breaks: truncated}]}", platform.ErrMalformed},
		{"a defect of no word", "{sanitized: cap, defects: [{path: /redfish/v1/Oem/Dup}]}", platform.ErrMalformed},
		{"a defect of no path", "{sanitized: cap, defects: [{breaks: duplicate-name}]}", platform.ErrMalformed},
		{"a path declared twice", "{sanitized: cap, defects: [" + dupDefect + ", " +
			"{path: /redfish/v1/Oem/Dup, breaks: invalid-text}]}", platform.ErrMalformed},
		{"a defect with a field it has not", "{sanitized: cap, defects: [" +
			"{path: /redfish/v1/Oem/Dup, breaks: duplicate-name, why: x}]}", platform.ErrMalformed},
		{"more defects than a capture holds", "{sanitized: cap, defects: [" + strings.TrimSuffix(
			strings.Repeat("{path: /a, breaks: invalid-text}, ", 65), ", ") + "]}", platform.ErrMalformed},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := loaded(c.ref)
			if !errors.Is(err, c.want) || p != nil {
				t.Fatalf("Load = %v, %v; want %v", p, err, c.want)
			}
			if strings.Contains(testkit.Unplaced(err.Error()), "secret") {
				t.Errorf("error %q quotes the input", err)
			}
		})
	}
}

// Whatever a set lists, a tree loads with at most 16 captures, each of exactly one of its two forms and within its limits,
// none twice and none showing the conditions of another, or is refused in words that quote nothing.
func FuzzCaptures(f *testing.F) {
	for _, seed := range []string{"[]", "[{machine: bmc-1}]", "[{sanitized: cap}]", "[{machine: bmc-1, sanitized: cap}]",
		"[{}]", "[{sanitized: cap, on: [sw1]}]", "[{sanitized: cap, defects: [" + dupDefect + "]}]",
		"[{machine: bmc-1, defects: [" + dupDefect + ", " + badDefect + "]}]", "[{sanitized: cap, defects: [{path: /x}]}]",
		"[{sanitized: cap, defects: [" + dupDefect + ", " + dupDefect + "]}]", "[{sanitized: ../x}]",
		"[{sanitized: cap, defects: 1}]", "[{sanitized: cap, levels: {rly: REL-1.0}}]",
		"[{sanitized: cap, levels: {rly: REL-2.0}}]", "[{machine: bmc-1}, {sanitized: cap}]",
		"[{machine: bmc-1}, {machine: bmc-1}]",
		"[{machine: bmc-1, on: [sw1]}, {machine: bmc-1, on: [sw1, sw1]}]", "[{sanitized: a}, {sanitized: a, unit: u1}]",
		"[{machine: bmc-1}, {sanitized: cap, hostPower: off}]", "[{machine: bmc-1}, {sanitized: cap, hostPower: on}]",
		"[{machine: bmc-1, hostPower: off}]", "[{sanitized: cap, unit: u1}, {sanitized: cap2, unit: u1}]",
		"[{sanitized: cap, unit: U1}]", "[{sanitized: cap, states: [a, a]}]", "[{sanitized: cap, states: [no-such]}]",
		"[{sanitized: a, levels: {rly: REL-1.0}}, {sanitized: b, levels: {rly: REL-1.0}}]", "{machine: bmc-1}", "[1]", "[[]]",
		"[" + strings.TrimSuffix(strings.Repeat("{sanitized: c1, unit: a}, ", 17), ", ") + "]"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, list string) {
		p, err := platform.Load(tree(edit(bmcSet, machineRef, "captures: "+list)), b1)
		if err != nil {
			if !words.MatchString(testkit.Unplaced(strings.TrimPrefix(err.Error(), "platform: "+bmcSet+" "))) &&
				!errors.Is(err, platform.ErrMalformed) && !errors.Is(err, platform.ErrTooLarge) &&
				!errors.Is(err, platform.ErrReference) && !errors.Is(err, platform.ErrKey) {
				t.Fatalf("refused as %v", err)
			}
			return
		}
		caps := p.Sets["bmc"].Captures
		if len(caps) < 1 || len(caps) > 16 {
			t.Fatalf("loaded %d captures", len(caps))
		}
		for i, c := range caps {
			if (c.Machine == "") == (c.Sanitized == "") || c.Sanitized != "" && len(c.On) > 0 || len(c.Defects) > 64 ||
				c.HostPower != "" && (c.HostPower != platform.PowerOff || c.Machine != "") || len(c.States) > 8 ||
				len(c.Unit) > 32 || c.Unit != strings.ToLower(c.Unit) {
				t.Fatalf("loaded the capture %+v", c)
			}
			for _, d := range caps[:i] {
				if c.Machine == d.Machine && c.Sanitized == d.Sanitized && slices.Equal(slices.Sorted(slices.Values(c.On)),
					slices.Sorted(slices.Values(d.On))) {
					t.Fatalf("loaded %+v twice", c)
				}
			}
			seen := map[string]bool{}
			for _, d := range c.Defects {
				if seen[d.Path] || d.Path == "" || d.Breaks != jsondoc.DuplicateName && d.Breaks != jsondoc.InvalidText {
					t.Fatalf("loaded the defect %+v", d)
				}
				seen[d.Path] = true
			}
		}
	})
}

// listCase is a list of captures of the base BMC set, on a tree that declares the states s1 to s9, and what Load says of it.
type listCase struct {
	name, list string
	want       error
}

func loadLists(t *testing.T, cases ...listCase) {
	t.Helper()
	declared := statesHead
	for i := 1; i <= 9; i++ {
		declared += fmt.Sprintf("  s%d: {what: a state}\n", i)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := edit(bmcSet, machineRef, "captures: "+c.list)
			files["states.yaml"] = declared
			p, err := platform.Load(tree(files), b1)
			if !errors.Is(err, c.want) || (c.want == nil) != (p != nil) {
				t.Fatalf("Load = %v, %v; want %v", p, err, c.want)
			}
		})
	}
}

// A set lists from one to sixteen captures, under the one key.
func TestCapturesList(t *testing.T) {
	most := "[{machine: bmc-1}"
	for i := 1; i < 16; i++ {
		most += fmt.Sprintf(", {sanitized: c%d, unit: u%d}", i, i)
	}
	t.Run("T-MODEL-304", func(t *testing.T) {
		loadLists(t,
			listCase{"the most entries", most + "]", nil},
			listCase{"one entry more", most + ", {sanitized: c16, unit: u16}]", platform.ErrMalformed},
			listCase{"no entry", "[]", platform.ErrMalformed})
		t.Run("a capture under a key of its own", func(t *testing.T) {
			_, err := platform.Load(tree(edit(bmcSet, machineRef, "capture: {machine: bmc-1}")), b1)
			if !errors.Is(err, platform.ErrMalformed) {
				t.Errorf("Load = %v, want ErrMalformed", err)
			}
		})
	})
}

// The tags of a capture: a host power only where it is off, a unit that is a short lower-case label, and at most eight
// states, none twice.
func TestCaptureTags(t *testing.T) {
	one := func(name, tags string, want error) listCase {
		return listCase{name, "[{machine: bmc-1}, {sanitized: cap, " + tags + "}]", want}
	}
	t.Run("T-MODEL-305", func(t *testing.T) {
		loadLists(t,
			one("every tag", "hostPower: off, unit: u1, states: [s1]", nil),
			one("a power the entry states as the default", "hostPower: on", platform.ErrMalformed),
			one("a power that is no word", "hostPower: standby", platform.ErrMalformed),
			one("a unit with upper case", "unit: U1", platform.ErrMalformed),
			one("a unit that starts with a digit", "unit: 1u", platform.ErrMalformed),
			one("a unit of the most characters", "unit: a"+strings.Repeat("b", 31), nil),
			one("a unit of one character more", "unit: a"+strings.Repeat("b", 32), platform.ErrMalformed),
			one("eight states", "states: [s1, s2, s3, s4, s5, s6, s7, s8]", nil),
			one("nine states", "states: [s1, s2, s3, s4, s5, s6, s7, s8, s9]", platform.ErrMalformed),
			one("a state twice", "states: [s1, s1]", platform.ErrMalformed))
	})
}

// Captures of two machines, or of one machine on different switches, are two captures: only the same one twice is refused.
func TestCapturesDiffer(t *testing.T) {
	t.Run("T-MODEL-306", func(t *testing.T) {
		loadLists(t,
			listCase{"two machines", "[{machine: bmc-1}, {machine: bmc-2, levels: {rly: REL-1.0}}]", nil},
			listCase{"a machine on other switches", "[{machine: bmc-1}, {machine: bmc-1, on: [sw1], levels: {rly: REL-1.0}}]",
				nil},
			listCase{"a machine and a sanitized capture", "[{machine: bmc-1}, {sanitized: bmc-1, levels: {rly: REL-1.0}}]", nil},
			listCase{"the same machine twice", "[{machine: bmc-1}, {machine: bmc-1, levels: {rly: REL-1.0}}]",
				platform.ErrMalformed},
			listCase{"the same switches in another order", "[{machine: bmc-1, on: [sw1, sw2]}, " +
				"{machine: bmc-1, on: [sw2, sw1], levels: {rly: REL-1.0}}]", platform.ErrMalformed},
			listCase{"the same sanitized capture twice", "[{sanitized: a, unit: u1}, {sanitized: a, unit: u2}]",
				platform.ErrMalformed})
	})
}

// No two captures of a set show the same conditions, but for a machine beside a sanitized capture: the machine is the
// capture as scenarios start it, so it shows the conditions the capture does.
func TestCapturesConditions(t *testing.T) {
	t.Run("T-MODEL-307", func(t *testing.T) {
		loadLists(t,
			listCase{"two sanitized captures", "[{sanitized: a}, {sanitized: b}]", platform.ErrMalformed},
			listCase{"two machines", "[{machine: bmc-1}, {machine: bmc-2}]", platform.ErrMalformed},
			listCase{"two sanitized captures of one unit", "[{sanitized: a, unit: u1}, {sanitized: b, unit: u1}]",
				platform.ErrMalformed},
			listCase{"two sanitized captures of other units", "[{sanitized: a, unit: u1}, {sanitized: b, unit: u2}]", nil},
			listCase{"two sanitized captures of other powers", "[{sanitized: a}, {sanitized: b, hostPower: off}]", nil},
			listCase{"two sanitized captures of other levels",
				"[{sanitized: a, levels: {rly: REL-1.0}}, {sanitized: b, levels: {rly: REL-2.0}}]", nil},
			listCase{"two sanitized captures of the same states in two orders",
				"[{sanitized: a, states: [s1, s2]}, {sanitized: b, states: [s2, s1]}]", platform.ErrMalformed},
			listCase{"two sanitized captures, one of a state more",
				"[{sanitized: a, states: [s1, s2]}, {sanitized: b, states: [s1]}]", nil},
			listCase{"a sanitized capture, then a machine", "[{sanitized: cap}, {machine: bmc-1}]", nil},
			listCase{"a machine, then a sanitized capture", "[{machine: bmc-1}, {sanitized: cap}]", nil})
	})
}
