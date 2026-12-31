// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/pcie/pci"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	pciFile = "pci/host/a.yaml"
	pciBase = `apiVersion: roost/v1
kind: PCILayout
source:
  from: an invented machine
  listings: [{form: functions, sha256: 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef}]
firmware: {bios.fw: 0.0a}
functions:
  - {address: 0001:00:00.0, root: 0001:00, bus: 01, id: aaaa:0001, class: 060400, subsystem: 0000:0000, revision: 00,
     numa: 0, link: {speed: 32GT/s, width: 16}, maxLink: {speed: 32GT/s, width: 16}}
  - {address: 0001:01:00.0, parent: 0001:00:00.0, id: bbbb:0002, class: 030200, part: gpu1,
     unsaid: [subsystem, revision, numa, link, maxLink]}
  - {address: 0001:05:00.0, root: 0001:00, id: aaaa:0001, class: 060400, numa: none,
     unsaid: [parent, bus, subsystem, revision, link, maxLink]}
  - {address: 0002:05:00.0, id: aaaa:0003, class: 010802, numa: 0,
     unsaid: [root, parent, subsystem, revision, link, maxLink]}
`
)

// changed is the layout with old replaced by new, which must change it.
func changed(old, new string) string {
	out := strings.Replace(pciBase, old, new, 1)
	if out == pciBase {
		panic("changed: the layout has no " + old)
	}
	return out
}

func TestPCILayout(t *testing.T) {
	t.Run("a bundle that states the versions of a layout has it, and another has none", func(t *testing.T) {
		fsys := tree(map[string]string{pciFile: pciBase})
		l := load(t, fsys, b1).PCI["host"]
		if l == nil || len(l.Functions) != 4 || l.Functions[1].Parent.String() != "0001:00:00.0" ||
			l.Functions[1].Part != "gpu1" || *l.Functions[2].NUMA != pci.NoNode || l.Functions[0].Link.Speed != "32GT/s" {
			t.Fatalf("b1: %+v", l)
		}
		if p := load(t, fsys, b2); len(p.PCI) != 0 {
			t.Errorf("b2, which states no version: %+v", p.PCI)
		}
	})
	t.Run("each bundle has the layout of its own versions, read together too", func(t *testing.T) {
		b2File := with("bundles/b2.yaml", "kind: Bundle\n", "kind: Bundle\ncomponents: {bios.fw: \"0.0b\"}\n")
		pls, err := platform.LoadBundles(tree(map[string]string{pciFile: pciBase, "bundles/b2.yaml": b2File,
			"pci/host/b.yaml": changed("0.0a", "0.0b")}), []string{"b1", "b2"})
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"0.0a", "0.0b"} {
			if got := pls[i].PCI["host"].Firmware["bios.fw"]; got != want {
				t.Errorf("bundle %d has the layout for %q, want %q", i+1, got, want)
			}
		}
	})
	t.Run("a layout for no firmware is every bundle's", func(t *testing.T) {
		fsys := tree(map[string]string{pciFile: changed("firmware: {bios.fw: 0.0a}\n", "")})
		if load(t, fsys, b1).PCI["host"] == nil || load(t, fsys, b2).PCI["host"] == nil {
			t.Error("a bundle has none")
		}
	})
	t.Run("each computer has its own, for the same firmware too", func(t *testing.T) {
		p := load(t, tree(map[string]string{pciFile: pciBase, "pci/card/a.yaml": pciBase,
			"hardware.yaml": strings.Replace(with("hardware.yaml", "  host: {}", "  host: {}\n  card: {}"),
				"statechart:\n", "statechart:\n  card: {regions: [power]}\n", 1)}), b1)
		if len(p.PCI) != 2 || p.PCI["host"] == nil || p.PCI["card"] == nil {
			t.Errorf("%+v", p.PCI)
		}
	})
	t.Run("a layout may leave the far bus unsaid of a bridge that is a parent, as one made before that was read does",
		func(t *testing.T) {
			l := strings.Replace(changed("bus: 01, ", ""), "maxLink: {speed: 32GT/s, width: 16}}",
				"maxLink: {speed: 32GT/s, width: 16}, unsaid: [bus]}", 1)
			if load(t, tree(map[string]string{pciFile: l}), b1).PCI["host"].Functions[0].Secondary != nil {
				t.Error("the bus is filled in")
			}
		})
	t.Run("a tree with none has none", func(t *testing.T) {
		if p := load(t, tree(nil), b1); p.PCI != nil {
			t.Errorf("%+v", p.PCI)
		}
	})
	const secret = "HUNTER2"
	for name, c := range map[string]struct {
		file, body, at string
		is             error
	}{
		"a computer there is none of": {"pci/gpu1/a.yaml", pciBase, "", platform.ErrReference},
		"a name that is no id":        {"pci/host/a b.yaml", pciBase, "", platform.ErrMalformed},
		"a file beside the computers": {"pci/a.yaml", pciBase, "", platform.ErrMalformed},
		"an unknown key":              {pciFile, pciBase + "serial: " + secret + "\n", "", platform.ErrMalformed},
		"another kind":                {pciFile, changed("PCILayout", "Hardware"), "", platform.ErrVersion},
		"no source": {pciFile, changed("an invented machine", `""`), "/source/from",
			platform.ErrMalformed},
		"no listing": {pciFile, changed("[{form: functions", "[] #"), "/source/listings", platform.ErrMalformed},
		"more listings than are taken": {pciFile, changed("listings: [", "listings: ["+strings.Repeat("{form: paths, sha256: "+
			strings.Repeat("a", 64)+"}, ", 16)), "/source/listings", platform.ErrMalformed},
		"a form there is none of": {pciFile, changed("form: functions", "form: "+secret),
			"/source/listings/0", platform.ErrMalformed},
		"a digest that is none": {pciFile, changed("sha256: 0", "sha256: "),
			"/source/listings/0", platform.ErrMalformed},
		"firmware written empty": {pciFile, changed("{bios.fw: 0.0a}", "{}"), "/firmware", platform.ErrMalformed},
		"firmware of no component": {pciFile, changed("bios.fw", secret+".fw"), "/firmware/" + secret + ".fw",
			platform.ErrReference},
		"a version written empty":  {pciFile, changed("0.0a", `""`), "/firmware/bios.fw", platform.ErrReference},
		"no function":              {pciFile, strings.SplitAfter(pciBase, "0.0a}\n")[0], "/functions", platform.ErrMalformed},
		"a function with no id":    {pciFile, changed("id: bbbb:0002, ", ""), "/functions/1", platform.ErrMalformed},
		"a function with no class": {pciFile, changed("class: 030200, ", ""), "/functions/1", platform.ErrMalformed},
		"a part that is no component": {pciFile, changed("part: gpu1", "part: "+secret),
			"/functions/1/part", platform.ErrReference},
		"a fact left out unsaid": {pciFile, changed("numa: 0, link", "link"),
			"/functions/0/unsaid", platform.ErrMalformed},
		"a parent left out unsaid": {pciFile, changed("unsaid: [parent, bus", "unsaid: [bus"),
			"/functions/2/unsaid", platform.ErrMalformed},
		"a root left out unsaid": {pciFile, changed("unsaid: [root, ", "unsaid: ["),
			"/functions/3/unsaid", platform.ErrMalformed},
		"a bridge's bus left out": {pciFile, changed("[parent, bus, ", "[parent, "),
			"/functions/2/unsaid", platform.ErrMalformed},
		"a fact said, and unsaid too": {pciFile, changed("[subsystem, revision, numa", "[parent, subsystem, revision, numa"),
			"/functions/1/unsaid", platform.ErrMalformed},
		"an unsaid that is no fact": {pciFile, changed("numa, link, maxLink]", "numa, link, maxLink, "+secret+"]"),
			"/functions/1/unsaid", platform.ErrMalformed},
		"functions that make no tree": {pciFile, changed("class: 060400", "class: 060000"),
			"/functions/0", platform.ErrMalformed},
		"an address that is none": {pciFile, changed("address: 0001:01:00.0", "address: "+secret), "", platform.ErrMalformed},
		"a parent that is not in it": {pciFile, changed("parent: 0001:00:00.0", "parent: 0001:00:01.0"),
			"/functions/1", platform.ErrMalformed},
		"a function that is there now": {pciFile, changed("address: 0002:05:00.0", "address: 0001:05:00.0"),
			"/functions/3", platform.ErrMalformed},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{c.file: c.body}), b1)
			if !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.file) ||
				strings.Contains(testkit.Unplaced(err.Error()), secret) ||
				c.at != "" && !strings.Contains(err.Error(), ": "+c.at+": ") {
				t.Errorf("err %v, want %v at %s of %s", err, c.is, c.at, c.file)
			}
		})
	}
	for name, second := range map[string]string{"no firmware": changed("firmware: {bios.fw: 0.0a}\n", ""), "the same": pciBase,
		"another firmware, so that a bundle may state both": changed("bios.fw: 0.0a", "gpu.fw: g-1.4")} {
		t.Run("a second layout for "+name+" is refused", func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{pciFile: pciBase,
				"pci/host/b.yaml": second}), b2)
			if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), "pci/host/b.yaml") {
				t.Errorf("err %v", err)
			}
		})
	}
}

func TestNewPCILayout(t *testing.T) {
	listing := func(text string) *pci.Listing {
		l, err := pci.Read(strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	all := listing("0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400 numa=0 driver= root=pci0001:00\n" +
		"0001:01:00.0 vendor=0xbbbb device=0x0002 class=0x030200 numa=0 driver= root=pci0001:00\n")
	paths := listing("/sys/devices/pci0001:00/0001:00:00.0/0001:01:00.0\n")
	gpu := pci.Address{Domain: 1, Bus: 1}
	t.Run("what is written is read back, says what it lacks and passes the check of its tree", func(t *testing.T) {
		l, err := platform.NewPCILayout("an invented machine", map[string]string{"bios.fw": "0.0a"},
			map[pci.Address]string{gpu: "gpu1"}, all, paths)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Functions[0].Unsaid; !slices.Equal(got, []string{"subsystem", "revision", "link", "maxLink"}) {
			t.Errorf("unsaid %v", got)
		}
		if l.Functions[1].Part != "gpu1" || l.Source.Listings[1] !=
			(platform.PCIListing{Form: pci.FormPaths, SHA256: paths.SHA256}) {
			t.Errorf("%+v", l)
		}
		out, err := yaml.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		if err := platform.CheckPCILayout(tree(nil), "host", "a", out); err != nil {
			t.Errorf("%v in\n%s", err, out)
		}
		if n := strings.Count(string(out), "\n  "); n < 2 || !strings.Contains(string(out), "\n    - {address:") {
			t.Errorf("a function is not on a line of its own:\n%s", out)
		}
		// The file it would take the place of does not count, and another for the same firmware does.
		if err := platform.CheckPCILayout(tree(map[string]string{pciFile: pciBase}), "host", "a", out); err != nil {
			t.Error(err)
		}
		err = platform.CheckPCILayout(tree(map[string]string{pciFile: pciBase}), "host", "b", out)
		if !errors.Is(err, platform.ErrMalformed) {
			t.Error(err)
		}
	})
	t.Run("a function that only a path names has no id", func(t *testing.T) {
		if _, err := platform.NewPCILayout("x", nil, nil, paths); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("a part of a function that is not listed", func(t *testing.T) {
		if _, err := platform.NewPCILayout("x", nil, map[pci.Address]string{{Domain: 9}: "gpu1"}, all); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("listings that disagree", func(t *testing.T) {
		other := listing("0001:00:00.0 vendor=0xaaaa device=0x0009 class=0x060400\n")
		if _, err := platform.NewPCILayout("x", nil, nil, all, other); !errors.Is(err, pci.ErrDiffer) {
			t.Error(err)
		}
	})
}

// FuzzPCILayout holds a layout's file to its rules: whatever it says, the tree is refused in a fixed class or has a layout
// that is a tree and says of each function what it lacks, and that is the same when written and read again.
func FuzzPCILayout(f *testing.F) {
	f.Add(pciBase)
	f.Add(changed("firmware: {bios.fw: 0.0a}\n", ""))
	f.Add(changed("numa: none", "numa: null"))
	f.Fuzz(func(t *testing.T, doc string) {
		if doc == "" {
			t.Skip("an empty body removes the file from the test tree")
		}
		p, err := platform.Load(tree(map[string]string{pciFile: doc}), b1)
		if err != nil {
			if !errors.Is(err, platform.ErrMalformed) && !errors.Is(err, platform.ErrReference) &&
				!errors.Is(err, platform.ErrVersion) && !errors.Is(err, platform.ErrTooLarge) {
				t.Fatalf("refused as %v, want a fixed class", err)
			}
			return
		}
		l := p.PCI["host"]
		if l == nil {
			return // for versions that the bundle does not state
		}
		for _, x := range l.Functions {
			if x.Parent == nil && !x.OnRoot() && !slices.Contains(x.Unsaid, "parent") {
				t.Fatalf("%s has no place and does not say so", x.Address)
			}
		}
		out, err := yaml.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		if err := platform.CheckPCILayout(tree(nil), "host", "a", out); err != nil {
			t.Fatalf("%v of\n%s", err, out)
		}
	})
}
