// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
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
		many += "  p" + strconv.Itoa(i) + ": {type: integer, min: 1, max: 2, at: [/a#/" + strconv.Itoa(i) + "]}\n"
	}
	for i := range pointers {
		pointers[i] = "/a#/" + strconv.Itoa(i)
	}
	for name, entries := range map[string]string{
		"a name with an equals sign":    "  \"a=b\": {type: integer, min: 1, max: 2, at: [/a#/b]}\n",
		"a type that is none":           "  slot: {type: number, min: 1, max: 2, at: [/a#/b]}\n",
		"no type":                       "  slot: {min: 1, max: 2, at: [/a#/b]}\n",
		"no range":                      "  slot: {type: integer, at: [/a#/b]}\n",
		"half a range":                  "  slot: {type: integer, min: 1, at: [/a#/b]}\n",
		"a range that ends before":      "  slot: {type: integer, min: 2, max: 1, at: [/a#/b]}\n",
		"an empty string":               "  rack: {type: string, min: 0, max: 8, at: [/a#/b]}\n",
		"a string too long":             "  rack: {type: string, min: 1, max: 257, at: [/a#/b]}\n",
		"no pointer":                    "  slot: {type: integer, min: 1, max: 2, at: []}\n",
		"a path with no pointer":        "  slot: {type: integer, min: 1, max: 2, at: [/a]}\n",
		"a place twice":                 "  slot: {type: integer, min: 1, max: 2, at: [/a#/b, /a#/b]}\n",
		"a place under two slash forms": "  slot: {type: integer, min: 1, max: 2, at: [/a#/b, /a/#/b]}\n",
		"a place of two names": "  a: {type: integer, min: 1, max: 2, at: [/a#/b]}\n" +
			"  b: {type: integer, min: 1, max: 2, at: [/a#/b]}\n",
		"more places than a tree holds":  many,
		"more pointers than a place has": "  slot: {type: integer, min: 1, max: 2, at: [" + strings.Join(pointers, ", ") + "]}\n",
		"a link of the resource":         "  rack: {type: string, min: 1, max: 9, at: [\"/a#/@odata.id\"]}\n",
	} {
		if _, err := load(entries); !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), placementFile) {
			t.Errorf("%s: Load = %v, want %s refused as malformed", name, err, placementFile)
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
