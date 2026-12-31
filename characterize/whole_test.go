// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/start/admission"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// A scaffold's machine lists the members of every page the capture holds, and its result names a collection the capture lacks a
// page of.
func TestScaffoldPagedMachine(t *testing.T) {
	const chassis = "/redfish/v1/Chassis"
	const page = `{"@odata.type":"#ChassisCollection.ChassisCollection","Members":[{"@odata.id":"/redfish/v1/Chassis/2"}]`
	for _, c := range []struct {
		name, count, second string
		cuts                []Cut
	}{
		{"a capture that holds both pages", "", page + `}`, nil},
		{"a capture that lacks a third", "", page + `,"Members@odata.nextLink":"` + chassis + `?$skip=2"}`,
			[]Cut{{At: chassis, Members: 2}}},
		{"a capture that holds both pages, of a collection that counts more", `, "Members@odata.count": 3`, page + `}`,
			[]Cut{{At: chassis, Members: 2, Counted: true}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, machines.Crafted(t, machines.Replace("machines/plain.yaml",
				"collection: {type: ChassisCollection, name: Chassis, members: [/redfish/v1/Chassis/1]}",
				`body: {"@odata.type": "#ChassisCollection.ChassisCollection", Name: Chassis, `+
					`Members: [{"@odata.id": /redfish/v1/Chassis/1}], "Members@odata.nextLink": "/redfish/v1/Chassis?$skip=1"`+
					c.count+`}`)),
				"plain", "cap")
			answered(t, filepath.Join(dir, "captures/sanitized/cap"), chassis+"?$skip=1", c.second)
			was := verifyReport
			t.Cleanup(func() { verifyReport = was })
			verifyReport = func(sanitize.Output) (sanitize.Verdict, error) { return sanitize.Verdict{}, nil }
			res, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf", Machine: "mach"})
			if err != nil || !slices.Equal(res.Cuts, c.cuts) {
				t.Fatalf("Scaffold = %v, cuts %v, want %v", err, res.Cuts, c.cuts)
			}
			m, err := os.ReadFile(filepath.Join(dir, "machines/mach.yaml"))
			if err != nil || !strings.Contains(string(m), "/redfish/v1/Chassis/2") || strings.Contains(string(m), "nextLink") {
				t.Errorf("%v; the machine lacks the second page's member, or links to a page", err)
			}
		})
	}
}

// One resource at a path that the machine reader refuses does not stop the machine: it is left out and told.
func TestScaffoldLeavesOutAnOddPath(t *testing.T) {
	const odd = "/redfish/v1/Chassis/a%2Fb"
	dir := authortest.Roost(t, "plain", "cap")
	rewritten(t, filepath.Join(dir, "captures/sanitized/cap"), "/redfish/v1/Chassis/1", func(rec map[string]any) {
		rec["url"] = odd
	})
	was := verifyReport
	t.Cleanup(func() { verifyReport = was })
	verifyReport = func(sanitize.Output) (sanitize.Verdict, error) { return sanitize.Verdict{}, nil }
	res, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf", Machine: "mach"})
	want := []Odd{{odd, "a path with an escaped slash, backslash or dot"}}
	if err != nil || !slices.Equal(res.Odd, want) {
		t.Fatalf("Scaffold = %v, odd %v, want %v", err, res.Odd, want)
	}
	m, err := os.ReadFile(filepath.Join(dir, "machines/mach.yaml"))
	if err != nil || strings.Contains(string(m), odd) || !strings.Contains(string(m), "/redfish/v1/Systems/1") {
		t.Errorf("%v; the machine holds the odd path, or lacks the others", err)
	}
}

// A system, and the member that names the BMC's image, are bound where the capture keeps them, in either form of their path,
// and the capture starts on the tree. What no row can bind of a system that shows its power is told.
func TestScaffoldBindsThePathThatIsKept(t *testing.T) {
	const system, manager = "/redfish/v1/Systems/1", "/redfish/v1/Managers/1"
	const unnamed, between = "its path is one that no row can name", "its power state is neither On nor Off"
	for _, c := range []struct {
		name, power, system, manager string
		out                          []Odd
	}{
		{"bare paths", "Off", system, manager, nil},
		{"paths that close with a slash", "Off", system + "/", manager + "/", nil},
		{"a system that is on, with a slash", "On", system + "/", manager, nil},
		{"an escaped id", "Off", "/redfish/v1/Systems/Node%20A:1", manager, nil},
		{"an id with a brace", "Off", "/redfish/v1/Systems/{1}", manager, []Odd{{"/redfish/v1/Systems/?1?", unnamed}}},
		{"a system between on and off", "PoweringOn", system, manager, []Odd{{system, between}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Edit(t, dir, "families/plain.yaml", "defaults:\n", "key:\n  image: {role: manager, "+
				"pointer: /FirmwareVersion, pattern: '^(?P<version>[0-9.]+)$'}\n"+
				"  model: {role: manager, pointer: /ManagerType}\n  board: {role: manager, pointer: /Name}\ndefaults:\n")
			authortest.CaptureOf(t, dir, machines.Crafted(t, authortest.PowerOf(c.power)), "plain", "cap")
			moved(t, dir, system, c.system)
			moved(t, dir, manager, c.manager)
			was := verifyReport
			t.Cleanup(func() { verifyReport = was })
			verifyReport = func(sanitize.Output) (sanitize.Verdict, error) { return sanitize.Verdict{}, nil }
			res, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf"})
			if err != nil || !slices.Equal(res.Unbound, c.out) {
				t.Fatalf("Scaffold = %v, systems left out %v, want %v", err, res.Unbound, c.out)
			}
			r, err := roostdir.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			pl, err := r.Platform("scaf", "b1")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			off := false
			for _, set := range pl.Sets {
				for _, row := range set.Stated {
					got = append(got, row.Source+" "+row.At)
				}
				off = off || set.Captures[0].HostPower == platform.PowerOff
			}
			want := []string{"bmc.image.active " + c.manager + "#/FirmwareVersion"}
			if c.out == nil {
				want = append(want, "host.power "+c.system+"#/PowerState")
			}
			slices.Sort(got)
			if !slices.Equal(got, want) || off != (c.out == nil && c.power == "Off") {
				t.Errorf("rows %q, tagged off %v; want %q", got, off, want)
			}
			if err := Bound(r, admission.Request{Platform: "scaf", Bundle: "b1",
				Capture: &admission.Capture{Sanitized: "cap"}}); err != nil {
				t.Errorf("a start of the capture on the tree = %v", err)
			}
		})
	}
}

// moved is the capture cap of the roost at dir with every request of the path from made of the path to.
func moved(t *testing.T, dir, from, to string) {
	t.Helper()
	at := filepath.Join(dir, "captures/sanitized/cap/requests.jsonl")
	data, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	was, is := `"url":"`+from+`"`, `"url":"`+to+`"`
	if !strings.Contains(string(data), was) {
		t.Fatalf("the capture asked for no %s", from)
	}
	if err := os.WriteFile(at, []byte(strings.ReplaceAll(string(data), was, is)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A link to a next page that is a resource of its own stays, as the page does, and the members stay as they came.
func TestWholeKeepsALinkToAResource(t *testing.T) {
	const at = "/redfish/v1/Chassis"
	body := []byte(`{"@odata.id":"` + at + `","Members":[{"@odata.id":"` + at + `/1"}],"Members@odata.nextLink":"` +
		at + `/More"}`)
	s, _, err := importer.ImportRecords([]importer.Record{{Path: at, Status: 200, Body: body},
		{Path: at + "/More", Status: 200, Body: []byte(`{"Members":[]}`)}}, importer.Options{Family: "dmtf"})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.Resource(at)
	m, _ := object(body)
	got, cut, err := whole(s, r, m, func(int) error { return nil })
	if err != nil || cut != nil || !reflect.DeepEqual(got, m) {
		t.Errorf("whole = %v, %v, %v; want %v", got, cut, err, m)
	}
}

// A member of a later page that would be nested too deep in the machine is left out alone, which is told, and the link stays.
func TestWholeTellsAMemberItCannotRead(t *testing.T) {
	const at, link = "/redfish/v1/Chassis", `,"Members@odata.nextLink":"/redfish/v1/Chassis?$skip=1"`
	for _, c := range []struct {
		name  string
		count string
		lists int // the lists in the member, each in the one before, below the body, its members and itself
		want  []string
		cut   *Cut
	}{
		{"as deep as is read", "", maxDepth - 3, []string{at + "/1", at + "/2", at + "/3"}, nil},
		{"deeper", "", maxDepth - 2, []string{at + "/1", at + "/3"}, &Cut{Members: 2}},
		{"deeper, where the pages give fewer than are counted", `,"Members@odata.count":4`, maxDepth - 2,
			[]string{at + "/1", at + "/3"}, &Cut{Members: 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := []byte(`{"@odata.id":"` + at + `","Members":[{"@odata.id":"` + at + `/1"}]` + c.count + link + `}`)
			s, _, err := importer.ImportRecords([]importer.Record{{Path: at, Status: 200, Body: body},
				{Path: at + "?$skip=1", Status: 200, Body: []byte(`{"Members":[{"@odata.id":"` + at + `/2","Rv":` +
					strings.Repeat("[", c.lists) + strings.Repeat("]", c.lists) + `},{"@odata.id":"` + at + `/3"}]}`)}},
				importer.Options{Family: "dmtf"})
			if err != nil {
				t.Fatal(err)
			}
			r, _ := s.Resource(at)
			m, _ := object(body)
			got, cut, err := whole(s, r, m, func(int) error { return nil })
			if linked := memberOf(got, nextLink) != nil; err != nil || !slices.Equal(links(got, "Members"), c.want) ||
				!reflect.DeepEqual(cut, c.cut) || linked != (c.cut != nil) {
				t.Errorf("members %q, cut %+v, linked %v, %v; want %q and %+v", links(got, "Members"), cut, linked, err, c.want,
					c.cut)
			}
		})
	}
}
