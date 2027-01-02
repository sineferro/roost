// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
)

func decode(data []byte) (*plantfile.Plant, error) { return plantfile.Decode(bytes.NewReader(data)) }

// Every plant of the test roost, and one with outlets, is the same after JSON and back.
func TestDecode(t *testing.T) {
	r := testRoost(t)
	plants := map[string]*plantfile.Plant{"outlets": mustResolve(t, strips...), "sealed by hand": mustResolve(t)}
	files, _ := filepath.Glob("../../testing/roost/plants/*.yaml")
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".yaml")
		p, err := r.Plant(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		plants[name] = p
	}
	for name, p := range plants {
		data := asJSON(t, p)
		back, err := decode(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if !bytes.Equal(data, asJSON(t, back)) {
			t.Errorf("%s is another plant after JSON and back", name)
		}
	}
}

// What With gives and the plants above do not hold comes back as well.
func TestDecodeVariants(t *testing.T) {
	const idle = "  doors: {kind: chilled"
	for name, pairs := range map[string][]string{
		// The second hall has a stand that the first, as it resolves, no longer does.
		"two halls of one layout": {"loops:\n  trays: {kind", "  annex: {layout: sealed, push: 200}\nloops:\n  trays: {kind",
			"pumps: {at: sealed/row-2/3", "pumps: {at: annex/row-2/3"},
		"a cap from the rating": {"kinds:\n", "kinds:\n  capping: {c: {from: invented, delay: 1}}\n",
			"jobs:\n", "capping: {c: {kind: c, feed: power, of: [n1]}}\njobs:\n"},
		"a loop with pumps that serves nothing": {idle, "  idle: {kind: plates, water: {temperature: 30, flow: 80}}\n" + idle,
			"  loops:\n    trays:", "  loops:\n    idle: {from: [pumps/cdu]}\n    trays:"},
		"banks":  append(slices.Clone(strips), "outlets: 40", "banks: [{outlets: 10}, {outlets: 30}]"),
		"a load": {`"node-{1..2}": {}`, `"node-{1..2}": {load: 0.5}`},
	} {
		data := asJSON(t, mustResolve(t, pairs...))
		if back, err := decode(data); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if !bytes.Equal(data, asJSON(t, back)) {
			t.Errorf("%s is another plant after JSON and back", name)
		}
	}
	outside, err := resolve(t, &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{
		"a": {Platform: "sealed-leaf", In: "sealed"}}}, noJobs...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decode(asJSON(t, outside)); err != nil {
		t.Error("told from outside:", err)
	}
}

// member is what the JSON value v has at a path of names and numbers of lists.
func member(v any, path ...any) any {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			v = v.(map[string]any)[step]
		case int:
			v = v.([]any)[step]
		}
	}
	return v
}

// Each is the plant sealed of the test roost with more than a plant may have, or with a place that no list has.
func TestDecodeBounds(t *testing.T) {
	p, err := testRoost(t).Plant("sealed", nil)
	if err != nil {
		t.Fatal(err)
	}
	fill := func(v any, n int, with any) {
		for i := range n {
			v.(map[string]any)[fmt.Sprintf("x%d", i)] = with
		}
	}
	device := func(v any, path ...any) map[string]any {
		return member(v, append([]any{"platforms"}, path...)...).(map[string]any)
	}
	const outside = "a place outside of its lists"
	for name, c := range map[string]struct {
		change func(v any)
		says   string
	}{
		"units":  {func(v any) { fill(member(v, "units"), 1<<16, map[string]any{}) }, "more units"},
		"stands": {func(v any) { fill(member(v, "stands"), 1<<16, map[string]any{}) }, "more units"},
		"kinds":  {func(v any) { fill(member(v, "devices"), 256, nil) }, "more kinds"},
		"halls":  {func(v any) { fill(member(v, "halls"), 64, map[string]any{}) }, "more kinds"},
		"a slot twice": {func(v any) {
			rack := member(v, "racks", "sealed-rack").(map[string]any)
			rack["spots"] = append(rack["spots"].([]any), member(rack, "spots", 0))
		}, "or one twice"},
		"no name of a slot": {func(v any) {
			member(v, "racks", "sealed-rack", "spots", 0).(map[string]any)["name"] = "a/b"
		}, "no name of a slot"},
		"a mover": {func(v any) { device(v, "gpu-node", "air", "streams", 0, "past", 0)["movers"] = []any{99} }, outside},
		"a mover before a part": {func(v any) {
			stages := member(v, "platforms", "gpu-node", "air", "streams", 0, "past").([]any)
			for _, s := range stages {
				if parts, ok := member(s, "parts").([]any); ok && len(parts) > 0 {
					parts[0].(map[string]any)["behind"] = []any{99}
					return
				}
			}
		}, outside},
		"a part of a circuit": {func(v any) {
			stages := member(v, "platforms", "liquid-tray", "coolant", 0, "past").([]any)
			stages[0].(map[string]any)["parts"] = []any{map[string]any{"index": 99}}
		}, outside},
		"a supply of a stream": {func(v any) {
			device(v, "gpu-node", "air", "streams", 0, "past", 0)["supplies"] = []any{map[string]any{"index": 99}}
		}, outside},
		"stands of a hall": {func(v any) {
			room := member(v, "halls", "sealed", "room").(map[string]any)
			room["stands"] = slices.Repeat(room["stands"].([]any), 500)
		}, "/halls/sealed/room: more than"},
		"slots of a rack": {func(v any) {
			rack := member(v, "racks", "sealed-rack").(map[string]any)
			for i := range 4096 {
				rack["spots"] = append(rack["spots"].([]any), map[string]any{"name": fmt.Sprintf("x%d", i)})
			}
		}, "/racks/sealed-rack: more than"},
		"what manifolds serve": {func(v any) {
			m := member(v, "racks", "sealed-own-rack", "manifolds", 0).(map[string]any)
			m["serves"] = slices.Repeat([]any{"spare"}, 4097)
		}, "/racks/sealed-own-rack: more than"},
		"parts of a device": {func(v any) {
			d := device(v, "gpu-node")
			d["parts"] = slices.Repeat([]any{map[string]any{}}, 4097)
		}, "/platforms/gpu-node: more than"},
		"circuits": {func(v any) {
			d := device(v, "liquid-tray")
			d["coolant"] = slices.Repeat(d["coolant"].([]any), 33)
		}, "/platforms/liquid-tray: more than"},
		"no layer": {func(v any) {
			member(v, "halls", "sealed", "room", "physics").(map[string]any)["layers"] = 0
		}, "/halls/sealed/room/physics/layers: "},
		"layers past all": {func(v any) {
			member(v, "halls", "sealed", "room", "physics").(map[string]any)["layers"] = 9
		}, "/halls/sealed/room/physics/layers: "},
		"a stack past all": {func(v any) {
			member(v, "halls", "sealed", "room", "physics").(map[string]any)["stack"] = 1.5
		}, "/halls/sealed/room/physics/stack: "},
		"points of a curve": {func(v any) {
			points := slices.Repeat([]any{map[string]any{}}, 17)
			device(v, "gpu-node")["movers"] = []any{map[string]any{"curve": map[string]any{"inlet": points}}}
		}, "/platforms/gpu-node: more than"},
		"points of the parts of a curve": {func(v any) {
			points := slices.Repeat([]any{map[string]any{}}, 17)
			device(v, "gpu-node")["movers"] = []any{map[string]any{"curve": map[string]any{"parts": points}}}
		}, "/platforms/gpu-node: more than"},
		"parts that a curve follows": {func(v any) {
			of := slices.Repeat([]any{"x"}, 4097)
			device(v, "gpu-node")["movers"] = []any{map[string]any{"curve": map[string]any{"of": of}}}
		}, "/platforms/gpu-node: more than"},
		"no room": {func(v any) { member(v, "halls", "sealed").(map[string]any)["room"] = nil }, "left out"},
		"no feed": {func(v any) { device(v, "sealed-cdu")["feeds"] = []any{} }, outside},
	} {
		var v any
		if err := json.Unmarshal(asJSON(t, p), &v); err != nil {
			t.Fatal(err)
		}
		c.change(v)
		if _, err := decode(asJSON(t, v)); !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, not %q", name, err, c.says)
		}
	}
}

// changed are texts of the JSON of the sealed plant and what each is replaced with, to make a plant that With never gives.
var changed = map[string][2]string{
	"another version":   {`"apiVersion":"roost/v1"`, `"apiVersion":"roost/v2"`},
	"another kind":      {`"kind":"Plant"`, `"kind":"Site"`},
	"an unknown member": {`"kind":"Plant"`, `"kind":"Plant","extra":1`},
	"another case":      {`"kind":"Plant"`, `"Kind":"Plant"`},
	"another case deep": {`"idle":`, `"Idle":`},
	"a member twice":    {`"kind":"Plant"`, `"kind":"Plant","kind":"Plant"`},
	"a number":          {`"rating":90000`, `"rating":-1`},
	"a number left out": {`,"rating":90000`, ``},
	"a range":           {`"units":{`, `"units":{"x{1..9}/y":{"feeds":[],"load":1},`},
	"a name of nothing": {`"on":"wall"`, `"on":"door"`},
	"a feed":            {`"feeds":["power/`, `"feeds":["nothing/`},
	"no outlet given":   {`"feeds":["power/2"]`, `"feeds":["power"]`},
	"an outlet twice":   {`"feeds":["power/2"]`, `"feeds":["power/1"]`},
	"a load":            {`"load":1}`, `"load":7}`},
	"a unit":            {`"platform":"sealed-cdu"`, `"platform":"none"`},
	"a unit's loops":    {`"loops":["trays","trays"]`, `"loops":["trays"]`},
	"a pump's feed":     {`"feeds":["power","power"],"from"`, `"feeds":["cooling","power"],"from"`},
	"a door":            {`"doorLoop":"doors"`, `"doorLoop":"trays"`},
	"a volume":          {`"holds":"cold","volume":`, `"holds":"cold","volume":9`},
	"a stand":           {`"row":"row-1","number":1,"rack":"sealed-rack"}`, `"row":"row-1","number":9,"rack":"sealed-rack"}`},
	"a rack nobody has": {`"racks":{`, `"racks":{"spare":null,`},
	"a kind nobody has": {`"devices":{`, `"devices":{"spare":{"feeds":[{}]},`},
	"a place outside":   {`"name":"psu1","feed":0`, `"name":"psu1","feed":9`},
	"a second value":    {`{"apiVersion"`, `{}{"apiVersion"`},
}

func TestDecodeRefuses(t *testing.T) {
	r := testRoost(t)
	p, err := r.Plant("sealed", nil)
	if err != nil {
		t.Fatal(err)
	}
	withStrips := asJSON(t, mustResolve(t, strips...))
	for name, c := range changed {
		data := asJSON(t, p)
		if !bytes.Contains(data, []byte(c[0])) {
			data = withStrips
		}
		if !bytes.Contains(data, []byte(c[0])) {
			t.Errorf("%s: %s is in neither plant", name, c[0])
			continue
		}
		data = bytes.Replace(data, []byte(c[0]), []byte(c[1]), 1)
		if _, err := decode(data); !errors.Is(err, plantfile.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	long := append(slices.Clone(asJSON(t, p)), bytes.Repeat([]byte(" "), plantfile.MaxPlantBytes)...)
	if _, err := decode(long); !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "bytes") {
		t.Error("over the bytes:", err)
	}
}

func FuzzDecode(f *testing.F) {
	r, err := roostdirOpen()
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range []string{"sealed", "chain", "generator"} {
		p, err := r.Plant(name, nil)
		if err != nil {
			f.Fatal(err)
		}
		data := asJSON(f, p)
		f.Add(data)
		for _, c := range changed {
			f.Add(bytes.Replace(data, []byte(c[0]), []byte(c[1]), 1))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := decode(data)
		if err != nil {
			if !errors.Is(err, plantfile.ErrInvalid) {
				t.Fatalf("a refusal outside the vocabulary: %q", err)
			}
			return
		}
		if _, err := decode(asJSON(t, p)); err != nil {
			t.Fatal("what was read is refused as it is written:", err)
		}
	})
}
