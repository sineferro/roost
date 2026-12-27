// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// What a capture shows of the identity of parts whose resources the tree names is listed and proposed in the set that binds
// them, as the names kept for it, and once applied is neither listed nor doubted.
func TestProposeIdentity(t *testing.T) {
	t.Parallel()
	const set, hardware = "platforms/scaf/controllers/bmc/L1.yaml", "platforms/scaf/hardware.yaml"
	const accel, card = "/redfish/v1/Systems/1/Processors/Accel1", "/redfish/v1/Chassis/1/NetworkAdapters/Nic1"
	const function, second = card + "/NetworkDeviceFunctions/1", card + "/NetworkDeviceFunctions/2"
	const port = "/redfish/v1/Systems/1/EthernetInterfaces/P1"
	// owned is a roost with a tree scaffolded from a capture of the integrity machine, its parts named, each by the row of its
	// serial number.
	owned := func(t *testing.T) string {
		dir := authortest.Empty(t)
		authortest.Probed(t, dir, "", "integrity", "cap")
		if _, err := characterize.Scaffold(t.Context(),
			characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
			t.Fatalf("Scaffold = %v", err)
		}
		if fs := named(t, dir, "cap", characterize.Identity); len(fs) != 0 {
			t.Fatalf("proposed %+v of a tree that names no part", fs)
		}
		authortest.Edit(t, dir, hardware, "\npower:\n",
			"\ncomponents:\n  accel1:\n    kind: accelerator\n  nic1:\n    kind: nic\npower:\n")
		authortest.Edit(t, dir, set, "stated:\n", "stated:\n  - at: "+accel+"#/SerialNumber\n    source: q:accel1.serial\n"+
			"  - at: "+card+"#/SerialNumber\n    source: q:nic1.serial\n")
		return dir
	}
	listed := func(t *testing.T, dir string) (places []string) {
		all, err := characterize.Find(characterize.Request{Roost: dir, Capture: "cap"})
		if err != nil {
			t.Fatalf("Find = %v", err)
		}
		for _, g := range all[0].Gaps {
			if g.Class == characterize.Identity {
				places = append(places, g.File+" "+g.Pointer)
			}
		}
		return places
	}
	want := map[string]string{accel + "#/PartNumber": "q:accel1.part-number", accel + "#/UUID": "q:accel1.uuid",
		card + "#/PartNumber": "q:nic1.part-number", port + "#/MACAddress": "q:nic1.mac.P1",
		function + "#/Ethernet/PermanentMACAddress": "q:nic1.mac.P1",
		function + "#/InfiniBand/PermanentPortGUID": "q:nic1.guid.P1",
		function + "#/InfiniBand/PermanentNodeGUID": "q:nic1.guid", second + "#/InfiniBand/PermanentNodeGUID": "q:nic1.guid",
		second + "#/InfiniBand/PermanentPortGUID": "q:nic1.guid.2"}

	t.Run("proposed, applied and settled", func(t *testing.T) {
		dir := owned(t)
		if got := listed(t, dir); len(got) != len(want) || !slices.ContainsFunc(got, func(g string) bool {
			return g == set+" "+accel+"#/UUID"
		}) {
			t.Errorf("listed %q, want the %d places in %s", got, len(want), set)
		}
		text := printed(t, dir, "cap")
		fs := of(fragments(t, text), characterize.Identity)
		for at, source := range want {
			row := `- at: "` + at + "\"\n  source: \"" + source + "\"\n"
			if !slices.ContainsFunc(fs, func(f fragment) bool { return f.File == set && f.At == "/stated" && f.YAML == row }) {
				t.Errorf("no fragment holds\n%sof %+v", row, fs)
			}
		}
		if len(fs) != len(want) {
			t.Errorf("proposed %d rows, want %d", len(fs), len(want))
		}
		authortest.ApplyPrinted(t, dir, text)
		if got := listed(t, dir); len(got) != 0 {
			t.Errorf("listed %q once applied", got)
		}
		p, err := platform.Load(os.DirFS(filepath.Join(dir, "platforms/scaf")), platform.Selection{Bundle: "b1"})
		if err != nil {
			t.Fatalf("Load = %v", err)
		}
		if doubts := p.Doubts(profile.Table{}); len(doubts) != 0 {
			t.Errorf("Doubts = %q once applied", doubts)
		}
	})
	t.Run("a signal that has the name keeps it", func(t *testing.T) {
		dir := owned(t)
		authortest.Edit(t, dir, hardware, "\npower:\n", "\nsignals:\n  accel1.uuid:\n    from: 7\npower:\n")
		if got := listed(t, dir); len(got) != len(want)-1 || slices.Contains(got, set+" "+accel+"#/UUID") {
			t.Errorf("listed %q, want all but the UUID", got)
		}
	})
	t.Run("a place that another capture of the set lacks is judged", func(t *testing.T) {
		dir := owned(t)
		numberless := machines.Crafted(t, machines.Replace("machines/integrity.yaml", "PartNumber: ACC-100,\n", "\n"))
		authortest.Probed(t, dir, numberless,
			"integrity", "other")
		authortest.Edit(t, dir, set, "captures:\n", "captures:\n  - sanitized: other\n    states: [second]\n")
		fs := named(t, dir, "cap", characterize.Identity)
		judged := slices.DeleteFunc(slices.Clone(fs), func(f fragment) bool { return f.YAML != "" })
		if len(judged) != 1 || judged[0].Count != 1 || len(fs) != len(want) || slices.ContainsFunc(fs, func(f fragment) bool {
			return strings.Contains(f.YAML, "q:accel1.part-number")
		}) {
			t.Errorf("proposed %+v, want the part number judged and the rest proposed", fs)
		}
	})
}
