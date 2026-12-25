// SPDX-License-Identifier: BSD-3-Clause

package machines_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/machines"
)

func TestUnreached(t *testing.T) {
	t.Parallel()
	t.Run("the mockup's four orphans are the resources no followed link reaches", func(t *testing.T) {
		want := []string{
			"/redfish/v1/AccountService/Accounts/2",
			"/redfish/v1/Chassis/1U/Sensors/CPU1Power",
			"/redfish/v1/Systems/437XR1138R2/SecureBoot/SecureBootDatabases/dbDefault/Signatures/1",
			"/redfish/v1/Systems/437XR1138R2/SecureBoot/SecureBootDatabases/dbxDefault/Signatures/1",
		}
		if got := ours(t, "public-rackmount1").Unreached(t); !slices.Equal(got, want) {
			t.Errorf("unreached %v, want %v", got, want)
		}
	})
	t.Run("a machine whose resources are all linked has none unreached", func(t *testing.T) {
		for _, name := range []string{"plain", "relay", "stage"} {
			if got := ours(t, name).Unreached(t); len(got) != 0 {
				t.Errorf("machine %s: unreached %v, want none", name, got)
			}
		}
	})
}

// A resource is the machine file's, in a variant when switches are on, and a header counts what a controller's file
// writes under its name.
func TestResourceAndHeader(t *testing.T) {
	t.Parallel()
	relay := ours(t, "relay")
	if r := relay.Resource(t, system); r.Style != "bmc" || r.Allow != "GET, PATCH" {
		t.Errorf("the system is %s's with Allow %q, want the BMC's with GET, PATCH", r.Style, r.Allow)
	}
	if r := relay.Resource(t, "/redfish/v1/Systems"); len(r.Collection.Members) != 2 {
		t.Errorf("the systems are %v, want two", r.Collection.Members)
	}
	if r := relay.Resource(t, "/redfish/v1/Systems", "early"); len(r.Collection.Members) != 1 {
		t.Errorf("the systems at the early level are %v, want one", r.Collection.Members)
	}
	if !fails(func(tb testing.TB) { relay.Resource(tb, "/redfish/v1/Absent") }) {
		t.Error("a resource the file lacks did not fail the case")
	}
	if !fails(func(tb testing.TB) { relay.Resource(tb, system, "absent") }) {
		t.Error("a switch the file lacks did not fail the case")
	}
	pair := ours(t, "pair")
	for _, c := range []struct {
		m         *machines.M
		ctl, name string
		want      []string
	}{
		{pair, "near", "OData-Version", []string{"4.0", "4.0"}}, {relay, "relay", "pragma", []string{"no-cache"}},
		{relay, "bmc", "OData-Version", []string{"4.0"}}, {relay, "bmc", "Pragma", nil}, {relay, "absent", "Allow", nil},
	} {
		if got := c.m.Header(c.ctl, c.name); !slices.Equal(got, c.want) {
			t.Errorf("%s writes %q under %s, want %q", c.ctl, got, c.name, c.want)
		}
	}
}

func TestDeclared(t *testing.T) {
	t.Parallel()
	relay := ours(t, "relay")
	for _, c := range []struct{ name, path, pointer, want string }{
		{"a string", system, "/Name", `"System"`},
		{"a nested member", system, "/Actions/#ComputerSystem.Reset/target", `"` + system + `/Actions/ComputerSystem.Reset"`},
		{"a member the resource lacks", system, "/Nothing", ""},
		{"a number past 2^53", ports + "Link_0/Metrics", "/RXBytes", "9007199254740993"},
	} {
		if got := relay.Declared(t, c.path, c.pointer); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The loaders read the roost the machine is in: its families, and the bundles and tree its platform names.
func TestLoaders(t *testing.T) {
	t.Parallel()
	relay := ours(t, "relay")
	if !relay.Families(t).Has("relayed") || relay.Families(t).Has("nope") {
		t.Error("the families are not the roost's")
	}
	bundles := relay.Bundles(t)
	if len(bundles) == 0 {
		t.Fatal("the relay's platform holds no bundle")
	}
	pl := relay.PlatformAt(t, bundles[0])
	if _, ok := pl.Sets["bmc"]; !ok || len(pl.Hardware.Computers) == 0 {
		t.Errorf("the tree holds sets %v and computers %v, want the bmc's set and a host", pl.Sets, pl.Hardware.Computers)
	}
}

// A loader asked for what the machine lacks fails the test: a tree where it names none, a bundle the tree lacks.
func TestLoadersRefuse(t *testing.T) {
	t.Parallel()
	relay, plain := ours(t, "relay"), ours(t, "plain")
	for _, c := range []struct {
		name string
		run  func(tb testing.TB)
	}{
		{"bundles of no tree", func(tb testing.TB) { plain.Bundles(tb) }},
		{"a tree the machine does not name", func(tb testing.TB) { plain.PlatformAt(tb, "b1") }},
		{"a bundle the tree lacks", func(tb testing.TB) { relay.PlatformAt(tb, "b9") }},
	} {
		if !fails(c.run) {
			t.Errorf("%s: the test went on", c.name)
		}
	}
	if fails(func(tb testing.TB) { relay.PlatformAt(tb, relay.Bundles(tb)[0]) }) {
		t.Error("a bundle the tree has failed the test")
	}
}

// The place a platform binds a component's serial or running image to is read from its stated rows, and a platform that
// binds none has none.
func TestStatedPlaces(t *testing.T) {
	t.Parallel()
	relay, boot := ours(t, "relay"), ours(t, "boot")
	pl := relay.PlatformAt(t, relay.Bundles(t)[0])
	if component, at := machines.Replaceable(t, pl); component == "" || !strings.Contains(at, "#/") {
		t.Errorf("Replaceable = %q, %q, want a component and a place with a pointer", component, at)
	}
	if component, at := machines.Replaceables(boot.PlatformAt(t, boot.Bundles(t)[0])); component != "" || at != "" {
		t.Errorf("Replaceables of a platform binding no serial = %q, %q, want none", component, at)
	}
	if path, pointer := machines.Running(t, pl, "bmc", "image"); !strings.HasSuffix(path, "/BMC") || pointer != "/Version" {
		t.Errorf("Running = %q, %q, want the BMC's inventory entry and its Version", path, pointer)
	}
	if !fails(func(tb testing.TB) { machines.Running(tb, pl, "bmc", "absent") }) {
		t.Error("an image no stated row reads did not fail the case")
	}
}

// Members are listed from a collection built from them, and from one whose body is written out; a resource that lists
// none fails the case.
func TestMembers(t *testing.T) {
	t.Parallel()
	m, err := machinefile.Read([]byte(`apiVersion: roost/v1
kind: Machine
family: plain
styles: {bmc: {}}
resources:
  - path: /redfish/v1/Built
    style: bmc
    allow: GET
    collection: {type: SystemCollection, name: Built, members: [/redfish/v1/Systems/A]}
  - path: /redfish/v1/Written
    style: bmc
    allow: GET
    body: {Name: Written, Members: [{"@odata.id": /redfish/v1/Systems/B}, {"@odata.id": /redfish/v1/Systems/C}]}
  - path: /redfish/v1/Empty
    style: bmc
    allow: GET
    body: {Name: Empty, Members: []}
`))
	if err != nil {
		t.Fatal(err)
	}
	crafted := &machines.M{Name: "members", Machine: m}
	if got := crafted.Members(t, "/redfish/v1/Built"); !slices.Equal(got, []string{"/redfish/v1/Systems/A"}) {
		t.Errorf("a built collection lists %v", got)
	}
	written := []string{"/redfish/v1/Systems/B", "/redfish/v1/Systems/C"}
	if got := crafted.Members(t, "/redfish/v1/Written"); !slices.Equal(got, written) {
		t.Errorf("a written-out collection lists %v", got)
	}
	if !fails(func(tb testing.TB) { crafted.Members(tb, "/redfish/v1/Empty") }) {
		t.Error("a collection that lists none did not fail the case")
	}
}

// The component a serial row binds is found by the hole in its source, which the place takes from the component's name.
func TestReplaceables(t *testing.T) {
	t.Parallel()
	row := func(at, source string) platform.StatedRow {
		return platform.StatedRow{At: at, Stated: true, Source: source}
	}
	pl := func(rows ...platform.StatedRow) *platform.Platform {
		return &platform.Platform{Hardware: platform.Hardware{Components: map[string]platform.Component{
			"gpu3": {Kind: "gpu"}, "psu1": {Kind: "psu"}}},
			Sets: map[string]*platform.Set{"bmc": {ControllerSet: platform.ControllerSet{Stated: rows}}}}
	}
	component, at := machines.Replaceables(pl(row("/p/{n}#/SerialNumber", "q:gpu{n}.serial")))
	if component != "gpu3" || at != "/p/3#/SerialNumber" {
		t.Errorf("a templated row binds %q at %q, want gpu3 at /p/3#/SerialNumber", component, at)
	}
	component, at = machines.Replaceables(pl(row("/p/fixed#/SerialNumber", "q:psu1.serial")))
	if component != "psu1" || at != "/p/fixed#/SerialNumber" {
		t.Errorf("a plain row binds %q at %q, want psu1 at /p/fixed#/SerialNumber", component, at)
	}
	if component, at = machines.Replaceables(pl(row("/p/{n}#/Reading", "q:gpu{n}.temp0"))); component != "" || at != "" {
		t.Errorf("a row that binds no serial gave %q at %q, want none", component, at)
	}
}

// A family's relay skew is the one a node serves where it is a placeholder, and the machine's own where it is claimed.
func TestSkew(t *testing.T) {
	t.Parallel()
	own := 4 * time.Second
	for _, c := range []struct {
		name string
		from profile.From
		want time.Duration
	}{
		{"a placeholder", profile.Provisional, 7 * time.Second},
		{"a measured value", profile.Manual, own},
	} {
		if got := machines.SkewOf(own, profile.Value[time.Duration]{V: 7 * time.Second, From: c.from}); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A platform whose register lists a divergence has the need of that name, whatever its machine file says; one that
// lists none does not.
func TestDivergencesNeed(t *testing.T) {
	t.Parallel()
	if !slices.Contains(ours(t, "relay").Capabilities, "divergences") {
		t.Error("a platform with a divergence in its register lacks the need")
	}
	if slices.Contains(ours(t, "boot").Capabilities, "divergences") {
		t.Error("a platform with no register has the need")
	}
}

// The lane starts each machine as a check of its roost does: every start the check makes, with its switches turned on,
// and no other; a case that names a bundle alone takes the switches of the machine's first start there.
func TestLaneStarts(t *testing.T) {
	t.Parallel()
	want, err := machines.Starts("")
	if err != nil {
		t.Fatal(err)
	}
	var got []roostdir.Launch
	machines.Each(t, []string{machines.Platform}, func(t *testing.T, m *machines.M) {
		starts := m.Starts(t)
		got = append(got, starts...)
		var bundles []string
		for _, s := range starts {
			if !slices.Contains(bundles, s.Bundle) {
				bundles = append(bundles, s.Bundle)
				if on := m.On(t, s.Bundle); !slices.Equal(on, s.On) {
					t.Errorf("at %s a case turns on %v, want %v", s.Bundle, on, s.On)
				}
			}
		}
		if !slices.Equal(m.Bundles(t), bundles) {
			t.Errorf("the bundles are %v, want %v", m.Bundles(t), bundles)
		}
	})
	text := func(ls []roostdir.Launch) []string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Machine+" "+l.Bundle+" "+strings.Join(l.On, ","))
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(text(got), text(want)) {
		t.Errorf("the lane starts\n%q\nwant\n%q", text(got), text(want))
	}
}
