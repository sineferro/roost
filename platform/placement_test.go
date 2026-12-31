// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	placementFile = "placement.yaml"
	placementHead = "apiVersion: roost/v1\nkind: Placement\nentries:\n"
	slotAt        = "/redfish/v1/Chassis/1#/Location/PartLocation/LocationOrdinalValue"
)

func TestPlacement(t *testing.T) {
	load := func(entries string) (*platform.Platform, error) {
		return platform.Load(tree(map[string]string{placementFile: placementHead + entries}), b1)
	}

	p, err := load("  slot: {type: integer, min: 1, max: 27, at: [" + slotAt + ", /redfish/v1/Systems/1#/Oem/Slot]}\n" +
		"  rack: {type: string, min: 2, max: 8, at: [/redfish/v1/Chassis/1#/Oem/Rack]}\n")
	if err != nil {
		t.Fatal(err)
	}
	slot, rack := p.Placement.Entries["slot"], p.Placement.Entries["rack"]
	if want := []string{slotAt, "/redfish/v1/Systems/1#/Oem/Slot"}; !reflect.DeepEqual(slot.At, want) {
		t.Errorf("the slot is at %q, want %q", slot.At, want)
	}
	for _, c := range []struct {
		place       platform.Place
		value, want string // want is the JSON, "" for a value refused
	}{
		{slot, "1", "1"}, {slot, "27", "27"}, {slot, "0", ""}, {slot, "28", ""}, {slot, "", ""}, {slot, "x", ""},
		{slot, "01", ""}, {slot, "+1", ""}, {slot, "1.0", ""}, {slot, "99999999999999999999", ""},
		{rack, "R1", `"R1"`}, {rack, `a"b\c`, `"a\"b\\c"`}, {rack, "12345678", `"12345678"`}, {rack, "R", ""},
		{rack, "123456789", ""}, {rack, "R\n1", ""}, {rack, "R\u00e91", ""}, {rack, "R1,b", ""}, {rack, ",R", ""},
	} {
		got, ok := c.place.Value(c.value)
		if string(got) != c.want || ok != (c.want != "") {
			t.Errorf("%s of %d to %d: Value(%q) = %q, %t; want %q",
				c.place.Type, c.place.Min, c.place.Max, c.value, got, ok, c.want)
		}
	}

	many, pointers := "", make([]string, 65)
	for i := range 17 {
		many += "  p" + strconv.Itoa(i) + ": {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/" + strconv.Itoa(i) + "]}\n"
	}
	for i := range pointers {
		pointers[i] = "/redfish/v1/A#/" + strconv.Itoa(i)
	}
	// Each entry below differs from this one by the one thing that it is refused for.
	if _, err := load("  slot: {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b]}\n"); err != nil {
		t.Errorf("a place in order: Load = %v", err)
	}
	for name, entries := range map[string]string{
		"a name with an equals sign":    "  \"a=b\": {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b]}\n",
		"a type that is none":           "  slot: {type: number, min: 1, max: 2, at: [/redfish/v1/A#/b]}\n",
		"no type":                       "  slot: {min: 1, max: 2, at: [/redfish/v1/A#/b]}\n",
		"a range that ends before":      "  slot: {type: integer, min: 2, max: 1, at: [/redfish/v1/A#/b]}\n",
		"an empty string":               "  rack: {type: string, min: 0, max: 8, at: [/redfish/v1/A#/b]}\n",
		"a string too long":             "  rack: {type: string, min: 1, max: 257, at: [/redfish/v1/A#/b]}\n",
		"no pointer":                    "  slot: {type: integer, min: 1, max: 2, at: []}\n",
		"a path with no pointer":        "  slot: {type: integer, min: 1, max: 2, at: [/redfish/v1/A]}\n",
		"a place twice":                 "  slot: {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b, /redfish/v1/A#/b]}\n",
		"a place under two slash forms": "  slot: {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b, /redfish/v1/A/#/b]}\n",
		"a place of two names": "  a: {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b]}\n" +
			"  b: {type: integer, min: 1, max: 2, at: [/redfish/v1/A#/b]}\n",
		"more places than a tree holds":  many,
		"more pointers than a place has": "  slot: {type: integer, min: 1, max: 2, at: [" + strings.Join(pointers, ", ") + "]}\n",
	} {
		if _, err := load(entries); !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), placementFile) {
			t.Errorf("%s: Load = %v, want %s refused as malformed", name, err, placementFile)
		}
	}
}

func TestPlacementRange(t *testing.T) {
	const min, max = "/entries/slot/min: left out", "/entries/slot/max: left out"
	for name, c := range map[string]struct{ place, want string }{
		"an integer of no range":      {"type: integer, at: [" + slotAt + "]", min},
		"an integer of no greatest":   {"type: integer, min: -5, at: [" + slotAt + "]", max},
		"an integer of no least":      {"type: integer, max: 5, at: [" + slotAt + "]", min},
		"an integer of a null least":  {"type: integer, min: ~, max: 5, at: [" + slotAt + "]", min},
		"a range of zero, written so": {"type: integer, min: 0, max: 0, at: [" + slotAt + "]", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{placementFile: placementHead + "  slot: {" + c.place + "}\n"}), b1)
			if c.want == "" && err != nil || c.want != "" && !strings.HasSuffix(fmt.Sprint(err), c.want) {
				t.Errorf("Load = %v, want %q", err, c.want)
			}
		})
	}
}

// The words are asserted, as a path outside the service is refused too.
func TestPlacementAnnotation(t *testing.T) {
	for pointer, ok := range map[string]bool{"/@odata.id": false, "/Members@odata.count": false, "/Members/0/@odata.id": false,
		"/Oem/Slot": true, "/Oem/Slot@Vendor.Index": true} {
		_, err := platform.Load(tree(map[string]string{placementFile: placementHead +
			"  slot: {type: integer, min: 1, max: 2, at: [\"/redfish/v1/Systems/1#" + pointer + "\"]}\n"}), b1)
		if ok && err != nil || !ok && !strings.HasSuffix(fmt.Sprint(err), "/entries/slot/at/0: an annotation") {
			t.Errorf("%s: Load = %v, want it taken %v", pointer, err, ok)
		}
	}
}

// FuzzPlacement holds that whatever the file says, the tree loads with places whose range admits a value, or is refused in
// words that quote nothing of the file.
func FuzzPlacement(f *testing.F) {
	for _, seed := range []string{"  slot: {type: integer, min: 1, max: 27, at: [" + slotAt + "]}\n",
		"  rack: {type: string, min: 1, max: 9, at: [/a#/b, /c#/d~1e]}\n", "  slot: ~\n", "  slot: {type: qq9}\n",
		"  slot: {type: integer, min: -5, max: -5, at: [/a#/0]}\n", "  slot: {type: integer, min: 1.5, max: 2, at: [/a#/b]}\n"} {
		f.Add(placementHead+seed, "5")
	}
	f.Add(placementHead+"  rack: {type: string, min: 1, max: 9, at: [/a#/b]}\n", "R1,b")
	f.Fuzz(func(t *testing.T, doc, value string) {
		if doc == "" {
			t.Skip("an empty body removes the file from the test tree")
		}
		p, err := platform.Load(tree(map[string]string{placementFile: doc}), b1)
		if err != nil {
			if said, ok := strings.CutPrefix(err.Error(), "platform: "+placementFile+" "); ok &&
				!words.MatchString(testkit.Unplaced(said)) {
				t.Fatalf("refused as %v, want fixed words", err)
			}
			return
		}
		for name, place := range p.Placement.Entries {
			if place.Type == platform.PlaceInteger {
				if _, ok := place.Value(strconv.FormatInt(place.Min, 10)); !ok {
					t.Fatalf("%s refuses its least value", name)
				}
			} else if _, ok := place.Value(strings.Repeat("a", int(place.Max))); !ok {
				t.Fatalf("%s refuses a string of its greatest length", name)
			}
			if got, ok := place.Value(value); ok && (len(got) == 0 || strings.Contains(value, ",")) {
				t.Fatalf("%s takes a value and writes nothing, or takes one with a comma", name)
			}
		}
	})
}
