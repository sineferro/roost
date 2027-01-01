// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	placeHead = "apiVersion: roost/v1\nfrom: invented\nkind: "
	plLayout  = "platforms/p1/layout.yaml"
	plRack    = "racks/k1.yaml"
	plHall    = "halls/h1.yaml"
	plMachine = placeHead + "Layout\nsize: [440, 80, 700]\n"
	plK1      = placeHead + "Rack\nsize: [600, 2300, 1200]\nunits: 48\nslots:\n  \"n{1..2}\": {platform: p1, unit: 1}\n"
	plH1      = placeHead + "Hall\nsize: [9000, 3000, 9000]\nrows:\n" +
		"  a: {at: [0, 1200], faces: south, racks: {\"{1..3}\": k1}}\n" +
		"  b: {at: [0, 4800], faces: north, racks: {\"{1..3}\": k1}}\naisles:\n  hot: {contains: hot, rows: [a, b]}\n"
)

// placed is a roost with a layout, a rack and a hall, changed by edits: a body replaces a file, "" removes it.
func placed(t *testing.T, edits map[string]string) string {
	t.Helper()
	files := platformAt("p1", nil)
	files[plLayout], files[plRack], files[plHall] = plMachine, plK1, plH1
	maps.Copy(files, edits)
	maps.DeleteFunc(files, func(_, body string) bool { return body == "" })
	return made(t, files)
}

func TestPlacesRead(t *testing.T) {
	r, err := roostdir.Open(placed(t, nil))
	testkit.Must(t, err)
	defer r.Close()
	if m, err := r.Layout("p1"); err != nil || m.Size != [3]float64{440, 80, 700} {
		t.Errorf("Layout = %+v, %v", m, err)
	}
	if k, err := r.Rack("k1"); err != nil || len(k.Spots) != 2 || k.Spots[1].Unit != 3 {
		t.Errorf("Rack = %+v, %v", k, err)
	}
	if h, err := r.Hall("h1"); err != nil || len(h.Stands) != 6 || h.Stands[0].RearAisle != "hot" {
		t.Errorf("Hall = %+v, %v", h, err)
	}
	for _, name := range []string{"k2", "../racks/k1", ""} {
		if k, err := r.Rack(name); k != nil || err == nil || !strings.Contains(err.Error(), "is missing") {
			t.Errorf("Rack(%q) = %v, %v", name, k, err)
		}
		if h, err := r.Hall(name); h != nil || err == nil || !strings.Contains(err.Error(), "is missing") {
			t.Errorf("Hall(%q) = %v, %v", name, h, err)
		}
	}
}

func TestPlacesReadNoDirectory(t *testing.T) {
	dir := placed(t, map[string]string{plHall: "", "halls": "x"})
	r, err := roostdir.Open(dir)
	testkit.Must(t, err)
	defer r.Close()
	if _, err := r.Hall("h1"); err == nil || err.Error() != "roost: halls is not laid out as a roost: not a directory" {
		t.Errorf("Hall = %v", err)
	}
}

// What is wrong with a file is said of it, also where it is read for one that names it.
func TestPlacesReadBelow(t *testing.T) {
	r, err := roostdir.Open(placed(t, map[string]string{plLayout: placeHead + "Layout\n"}))
	testkit.Must(t, err)
	defer r.Close()
	const want = "roost: platforms/p1: platform: layout.yaml is not valid platform data: /size: is not a valid layout: " +
		"not a list of 3 numbers"
	if _, err := r.Hall("h1"); err == nil || err.Error() != want {
		t.Errorf("Hall = %v, want %s", err, want)
	}
}

func TestPlacesChecked(t *testing.T) {
	const bad = " is not a valid layout: "
	many := func(dir, body string, n int) map[string]string {
		out := map[string]string{}
		for i := range n {
			out[fmt.Sprintf("%s/x%d.yaml", dir, i)] = body
		}
		return out
	}
	for name, c := range map[string]struct {
		edits map[string]string
		want  string
	}{
		"a roost with all three": {nil, ""},
		"a rack of a platform with no layout": {map[string]string{plLayout: ""},
			"roost: racks/k1.yaml" + bad + "/slots/n{1..2}: no units, and no layout of a platform to tell them"},
		"a rack of no platform": {map[string]string{plRack: strings.Replace(plK1, "p1", "p2", 1)},
			"roost: racks/k1.yaml" + bad + "/slots/n{1..2}/platform: a platform that the roost does not have"},
		"a hall of no rack": {map[string]string{plHall: strings.Replace(plH1, "k1", "k2", 1)},
			"roost: halls/h1.yaml" + bad + "/rows/a/racks/{1..3}: a rack that the roost does not have"},
		"a hall and no racks": {map[string]string{plRack: ""},
			"roost: halls/h1.yaml" + bad + "/rows/a/racks/{1..3}: a rack that the roost does not have"},
		"a rack that is another file": {map[string]string{plRack: plH1}, "roost: racks/k1.yaml is of another kind"},
		"a file that is no rack": {map[string]string{"racks/README": "x"},
			"roost: racks is not laid out as a roost: an entry outside the layout; a later release may know it"},
		"halls that are a file": {map[string]string{plHall: "", "halls": "x"},
			"roost: halls is not laid out as a roost: not a directory"},
		"as many racks as may be": {many("racks", plK1, 255), ""},
		"too many racks":          {many("racks", plK1, 256), "roost: racks holds more entries than allowed: at most 256"},
		"too many halls":          {many("halls", plH1, 64), "roost: halls holds more entries than allowed: at most 64"},
		"a rack too large": {map[string]string{plRack: testkit.Pad(plK1, 64<<10+1)},
			"roost: racks/k1.yaml is over the byte limit"},
	} {
		t.Run(name, func(t *testing.T) {
			err := checks(placed(t, c.edits))
			if (err == nil) != (c.want == "") || err != nil && !testkit.Says(err.Error(), c.want) {
				t.Errorf("the check says %v, want %q", err, c.want)
			}
		})
	}
}

func TestPlacesNotices(t *testing.T) {
	ch, err := checked(t, placed(t, map[string]string{
		"platforms/p1/hardware.yaml": tree["hardware.yaml"] +
			"components: {gpu1: {kind: gpu}, gpu2: {kind: gpu}, all: {kind: chassis}}\n",
		plLayout: plMachine + "parts: {gpu1: {at: [0, 0, 0], size: [80, 40, 100]}}\nliquid: {main: {past: [gpu1]}}\n" +
			"airflow: rear-to-front\n",
	}))
	testkit.Must(t, err)
	want := []string{"platforms/p1/layout.yaml: no place is given for gpu2",
		"racks/k1.yaml: no manifold brings a coolant to n1, n2",
		"halls/h1.yaml: n1, n2, of each k1 in a, take their air from the hot aisle hot",
		"halls/h1.yaml: n1, n2, of each k1 in b, take their air from the hot aisle hot"}
	if got := ch.Notices(); !slices.Equal(got, want) {
		t.Errorf("the notices are %q", got)
	}
}

// The digest names the content that a check read, so it moves with these too.
func TestPlacesDigest(t *testing.T) {
	dir := placed(t, nil)
	was, err := roostdir.DigestOf(dir)
	testkit.Must(t, err)
	for _, file := range []string{plLayout, plRack, plHall} {
		path := filepath.Join(dir, file)
		body, err := os.ReadFile(path)
		testkit.Must(t, err)
		write(t, path, string(body)+"\n")
		now, err := roostdir.DigestOf(dir)
		testkit.Must(t, err)
		if now == was {
			t.Errorf("the digest does not move with %s", file)
		}
		was = now
	}
}

// A rack may hold a device, whose coolant decides whether a manifold may serve it, and what is wrong with it is said of it.
func TestPlacesDevice(t *testing.T) {
	const wet = placeHead + "Device\nparts: {board: {idle: 25, passes: 1, stores: 10}}\n" +
		"coolant: {main: {full: 6, capacity: 4e6, past: [board]}}\n"
	rack := plK1 + "  box: {device: d1, unit: 10, units: 2}\nphysics: {from: invented}\n"
	served := rack + "manifolds: {main: {serves: [box], drop: {flow: 6, drop: 10}}}\n"
	const refused = "roost: racks/k1.yaml is not a valid layout: "
	for name, c := range map[string]struct {
		rack, device string
		want         string
	}{
		"a device with coolant": {served, wet, ""},
		"a dry one": {served, devBox,
			refused + "/manifolds/main/serves: box is a device with no circuit of coolant"},
		"none":   {rack, "", refused + "/slots/box/device: a device that the roost does not have"},
		"broken": {rack, devWrong, "roost: devices/d1.yaml is not valid physics: /parts/board/load"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := placed(t, map[string]string{plRack: c.rack, devFile: c.device})
			r, err := roostdir.Open(dir)
			testkit.Must(t, err)
			defer r.Close()
			k, err := r.Rack("k1")
			for _, err := range []error{err, checks(dir)} {
				if (err == nil) != (c.want == "") || err != nil && !testkit.Says(err.Error(), c.want) &&
					!strings.Contains(err.Error(), "a signal, which a device has none of") {
					t.Errorf("it says %v, want %q", err, c.want)
				}
			}
			if c.want == "" && (k == nil || len(k.Spots) != 3 || k.Spots[2].Device != "d1" || k.Manifolds[0].Drop.Drop != 10) {
				t.Errorf("the rack is %+v", k)
			}
		})
	}
	ch, err := checked(t, placed(t, map[string]string{plRack: rack, devFile: wet}))
	testkit.Must(t, err)
	if got := ch.Notices(); !slices.Contains(got, "racks/k1.yaml: /physics: every number is invented") ||
		!slices.Contains(got, "racks/k1.yaml: no manifold brings a coolant to box") {
		t.Errorf("Notices = %q", got)
	}
}
