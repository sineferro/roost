// SPDX-License-Identifier: BSD-3-Clause

package pci_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/pci"
)

func join(t *testing.T, texts ...string) []pci.Function {
	t.Helper()
	ls := make([]*pci.Listing, len(texts))
	for i, text := range texts {
		ls[i] = read(t, text)
	}
	fs, err := pci.Join(ls...)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// places are the functions with their places alone: "<" and the parent, "/" and the root, or nothing.
func places(fs []pci.Function) []string {
	var out []string
	for _, f := range fs {
		s := f.Address.String()
		if f.Parent != nil {
			s += "<" + f.Parent.String()
		}
		if f.Root != nil {
			s += "/" + f.Root.String()
		}
		out = append(out, s)
	}
	return out
}

func TestJoin(t *testing.T) {
	whole := []string{"0001:00:00.0/0001:00", "0001:01:00.0<0001:00:00.0", "0001:02:00.0<0001:01:00.0",
		"0001:02:01.0<0001:01:00.0", "0001:03:00.0<0001:02:00.0", "0001:03:00.1<0001:02:00.0", "0001:80:00.0/0001:80"}
	for name, c := range map[string]struct {
		listings []string
		want     []string
	}{
		"a root alone says no parent but on its own bus": {[]string{functions}, []string{"0001:00:00.0/0001:00",
			"0001:01:00.0/0001:00", "0001:02:00.0/0001:00", "0001:02:01.0/0001:00", "0001:03:00.0/0001:00",
			"0001:03:00.1/0001:00", "0001:80:00.0/0001:80"}},
		"paths say every parent":                 {[]string{functions, paths}, whole},
		"in any order":                           {[]string{paths, functions}, whole},
		"with lspci, which says the same of two": {[]string{detailed, paths, functions}, whole},
		"the bus of a bridge says the parent of what is on it, and nothing says the switch's own": {
			[]string{functions, detailed}, []string{"0001:00:00.0/0001:00", "0001:01:00.0/0001:00", "0001:02:00.0<0001:01:00.0",
				"0001:02:01.0<0001:01:00.0", "0001:03:00.0<0001:02:00.0", "0001:03:00.1<0001:02:00.0", "0001:80:00.0/0001:80"}},
		"with no root said, the top of a tree has none": {[]string{detailed}, []string{"0001:01:00.0",
			"0001:02:00.0<0001:01:00.0", "0001:02:01.0<0001:01:00.0", "0001:03:00.0<0001:02:00.0"}},
		"a bridge that is not configured has nothing behind it": {[]string{"/sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0\n",
			"01:00.0 PCI bridge [0604]: Example [aaaa:0001]\n\tBus: primary=00, secondary=00, subordinate=00\n"},
			[]string{"0000:00:01.0/0000:00", "0000:01:00.0<0000:00:01.0"}},
		"a function of a bus has the parent of another": {[]string{functions,
			"/sys/devices/pci0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0/0001:03:00.0\n"}, whole},
	} {
		t.Run(name, func(t *testing.T) {
			if got := places(join(t, c.listings...)); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
	t.Run("a bridge that a path has something behind has that bus on its far side, and one with nothing says none",
		func(t *testing.T) {
			wantTold(t, join(t, paths), "0001:00:00.0 root=0001:00 bus=01", "0001:01:00.0 parent=0001:00:00.0 bus=02",
				"0001:02:00.0 parent=0001:01:00.0 bus=03", "0001:02:01.0 parent=0001:01:00.0",
				"0001:03:00.0 parent=0001:02:00.0", "0001:03:00.1 parent=0001:02:00.0", "0001:80:00.0 root=0001:80")
		})
	t.Run("a bridge with functions on more buses than one, as virtual ones past their card's, has the lowest on its far side",
		func(t *testing.T) {
			const spilt = "/sys/devices/pci0000:00/0000:00:01.0/0000:03:00.0\n" +
				"/sys/devices/pci0000:00/0000:00:01.0/0000:02:00.0\n"
			port := func(far string) string {
				return "0000:00:01.0 vendor=0xaaaa device=0x0001 class=0x060400 secondary_bus_number=" + far + "\n"
			}
			behind := []string{"0000:02:00.0 parent=0000:00:01.0", "0000:03:00.0 parent=0000:00:01.0"}
			wantTold(t, join(t, spilt), slices.Concat([]string{"0000:00:01.0 root=0000:00 bus=02"}, behind)...)
			for _, said := range []string{"1", "2"} {
				wantTold(t, join(t, spilt, port(said)), slices.Concat([]string{"0000:00:01.0 root=0000:00 bus=0" + said +
					" id=aaaa:0001 class=060400"}, behind)...)
			}
		})
	t.Run("a root said below a function whose own is unsaid is that function's", func(t *testing.T) {
		got := places(join(t, detailed, strings.Split(functions, "\n")[4]))
		if got[0] != "0001:01:00.0/0001:00" {
			t.Error(got)
		}
	})
	t.Run("the class of a function that lspci found off the bus is another listing's", func(t *testing.T) {
		off := "0001:80:00.0 Non-Volatile memory controller [0108]: Example [dddd:0004] (rev ff) (prog-if ff)\n" +
			"\t!!! Unknown header type 7f\n"
		fs := join(t, off, functions)
		wantTold(t, fs[len(fs)-1:], "0001:80:00.0 root=0001:80 id=dddd:0004 class=010802 numa=none")
	})
	t.Run("the forms agree on a function whose facts both give", func(t *testing.T) {
		sysfs := func(address, more string) string {
			return address + " vendor=0xbbbb device=0x0002 class=0x060400 " + more + "\n"
		}
		alone := join(t, detailed)
		both := join(t, detailed, sysfs("0001:01:00.0", "revision=0xa1 numa_node=0 current_link_speed=16.0 GT/s PCIe "+
			"current_link_width=8 max_link_speed=32.0 GT/s PCIe max_link_width=16 secondary_bus_number=2")+
			sysfs("0001:02:01.0", "revision=0x00 current_link_speed=2.5 GT/s PCIe current_link_width=0 secondary_bus_number=4"))
		if !reflect.DeepEqual(both, alone) {
			t.Errorf("%+v, want %+v", both, alone)
		}
	})
	t.Run("each fact is there from whichever listing gives it", func(t *testing.T) {
		wantTold(t, join(t, functions, detailed)[1:2], "0001:01:00.0 root=0001:00 bus=02 id=bbbb:0002 class=060400 revision=a1 "+
			"numa=0 link=16GT/sx|||||||| max=32GT/sx||||||||||||||||")
	})
}

func TestJoinRefuses(t *testing.T) {
	bridge := func(address, secondary string) string {
		return address + " PCI bridge [0604]: Example [aaaa:0001]\n" +
			"\tBus: primary=00, secondary=" + secondary + ", subordinate=ff\n"
	}
	for name, c := range map[string]struct {
		listings []string
		is       error
		names    string // the function that is refused
	}{
		"no listing": {nil, pci.ErrNothing, ""},
		"another device": {[]string{functions, strings.Replace(functions, "device=0x0004", "device=0x0005", 1)},
			pci.ErrDiffer, "0001:80:00.0"},
		"another class": {[]string{functions, strings.Replace(detailed, "[0200]", "[0207]", 1)}, pci.ErrDiffer, "0001:03:00.0"},
		"another root for a function than its parents lead to": {[]string{paths,
			strings.Replace(functions, "driver=net root=pci0001:00", "root=pci0001:01", 1)}, pci.ErrDiffer, "0001:03:00.0"},
		"two bridges to one bus": {[]string{bridge("00:01.0", "02") + bridge("00:02.0", "02")}, pci.ErrBuses,
			"0000:00:02.0"},
		"a bridge to the bus of a root": {[]string{functions, bridge("0001:00:00.0", "80")}, pci.ErrDiffer, "0001:80:00.0"},
		"two roots for one bus": {[]string{functions + "0001:80:01.0 vendor=0xdddd device=0x0004 class=0x010802 " +
			"root=pci0001:00\n"},
			pci.ErrDiffer, "0001:80:01.0"},
		"a path to a bus below the one a bridge has": {[]string{paths, bridge("0001:01:00.0", "03")}, pci.ErrDiffer,
			"0001:01:00.0"},
		"a path below a bridge that is not configured": {[]string{paths, bridge("0001:01:00.0", "00")}, pci.ErrDiffer,
			"0001:01:00.0"},
		"a bridge whose far bus is its own": {[]string{bridge("01:00.0", "01")}, pci.ErrOrder, "0000:01:00.0"},
		"a path in a circle, of a function whose root is said": {
			[]string{"/sys/devices/pci0000:00/0000:02:00.0/0000:01:00.0/0000:02:00.0\n"}, pci.ErrOrder, "0000:01:00.0"},
		"a path to bus 00 behind a bridge": {[]string{"/sys/devices/pci0000:00/0000:00:01.0/0000:00:02.0\n"}, pci.ErrOrder,
			"0000:00:01.0"},
		"a function on bus 00 with another root": {[]string{"0001:00:01.0 vendor=0xaaaa device=0x0001 class=0x020000 " +
			"root=pci0002:00\n"}, pci.ErrOrder, "0001:00:01.0"},
		"a path that goes down to its start": {[]string{"/sys/devices/pci0000:00/0000:02:00.0/0000:01:00.0\n"}, pci.ErrOrder,
			"0000:01:00.0"},
	} {
		t.Run(name, func(t *testing.T) {
			var ls []*pci.Listing
			for _, text := range c.listings {
				ls = append(ls, read(t, text))
			}
			_, err := pci.Join(ls...)
			if !errors.Is(err, c.is) {
				t.Fatalf("err %v, want %v", err, c.is)
			}
			if c.names != "" && !strings.HasPrefix(err.Error(), "function "+c.names+": ") {
				t.Errorf("err %v, want it to name %s", err, c.names)
			}
		})
	}
}

// A caller's own listing may name a parent that nothing lists.
func TestJoinNamesTheParentless(t *testing.T) {
	at, parent := pci.Address{Bus: 2}, pci.Address{Bus: 1}
	for _, root := range []*pci.Bus{nil, {}} {
		_, err := pci.Join(&pci.Listing{Functions: []pci.Function{{Address: at, Parent: &parent, Root: root}}})
		if !errors.Is(err, pci.ErrParent) || !strings.HasPrefix(err.Error(), "function 0000:02:00.0: ") {
			t.Error(err)
		}
	}
}

func TestCheck(t *testing.T) {
	const sound = `
- {address: "0000:00:00.0", root: "0000:00", bus: "01", class: "060400"}
- {address: "0000:01:00.0", parent: "0000:00:00.0", class: "060400"}
- {address: "0000:02:00.0", parent: "0000:01:00.0", class: "020000", numa: none, link: {width: 0},
   maxLink: {speed: 2.5GT/s, width: 1}}
- {address: "0000:03:00.0", parent: "0000:01:00.0", class: "020000"}
- {address: "0000:04:00.0", root: "0000:00", class: "020000"}
- {address: "0000:05:00.0", class: "020000"}
`
	check := func(t *testing.T, text string) (int, error) {
		t.Helper()
		var fs []pci.Function
		if err := yaml.Unmarshal([]byte(text), &fs); err != nil {
			t.Fatal(err)
		}
		return pci.Check(fs)
	}
	// A bridge may have functions on two buses: a card's virtual functions go past its own.
	if i, err := check(t, sound); err != nil {
		t.Fatalf("%d: %v", i, err)
	}
	for name, c := range map[string]struct {
		from, to string
		index    int
		is       error
	}{
		"a function twice":           {`"0000:03:00.0"`, `"0000:02:00.0"`, 3, pci.ErrTwice},
		"a parent that is not there": {`parent: "0000:00:00.0"`, `parent: "0000:00:01.0"`, 1, pci.ErrParent},
		"a parent that is no bridge": {`parent: "0000:01:00.0", class: "020000"}`,
			`parent: "0000:02:00.0", class: "020000"}`, 3, pci.ErrBridge},
		"its own parent":             {`parent: "0000:00:00.0"`, `parent: "0000:01:00.0"`, 1, pci.ErrOrder},
		"a cycle":                    {`root: "0000:00", bus: "01"`, `parent: "0000:01:00.0"`, 0, pci.ErrOrder},
		"a parent of another domain": {`"0000:03:00.0"`, `"0001:03:00.0"`, 3, pci.ErrOrder},
		"a far bus that is its own": {`"0000:00:00.0", class: "060400"`,
			`"0000:00:00.0", bus: "01", class: "060400"`, 1, pci.ErrOrder},
		"a bus under two bridges": {`"0000:03:00.0", parent: "0000:01:00.0"`,
			`"0000:02:00.1", parent: "0000:00:00.0"`, 3, pci.ErrBuses},
		"a bus under a root and more": {`"0000:03:00.0", parent: "0000:01:00.0"`,
			`"0000:02:00.1", root: "0000:02"`, 3, pci.ErrBuses},
		"a far bus with another parent": {`bus: "01"`, `bus: "02"`, 2, pci.ErrBuses},
		"a far bus of no bridge":        {`"0000:05:00.0"`, `"0000:05:00.0", bus: "06"`, 5, pci.ErrBridge},
		"a root and a parent":           {`parent: "0000:00:00.0"`, `parent: "0000:00:00.0", root: "0000:00"`, 1, pci.ErrRooted},
		"a root above its function":     {`"0000:04:00.0", root: "0000:00"`, `"0000:04:00.0", root: "0000:05"`, 4, pci.ErrOrder},
		"a root of another domain":      {`"0000:04:00.0", root: "0000:00"`, `"0000:04:00.0", root: "0001:00"`, 4, pci.ErrOrder},
		"a speed of no lane":            {`width: 1`, `width: 0`, 2, pci.ErrLink},
		"more lanes than there are":     {`width: 1`, `width: 64`, 2, pci.ErrLink},
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Replace(sound, c.from, c.to, 1)
			if text == sound {
				t.Fatal("nothing is changed")
			}
			if i, err := check(t, text); !errors.Is(err, c.is) || i != c.index {
				t.Errorf("%d: %v, want %d: %v", i, err, c.index, c.is)
			}
		})
	}
	t.Run("two bridges with one far bus", func(t *testing.T) {
		i, err := check(t, strings.Replace(sound, `"0000:04:00.0", root: "0000:00", class: "020000"`,
			`"0000:00:04.0", root: "0000:00", bus: "01", class: "060400"`, 1))
		if i != 4 || !errors.Is(err, pci.ErrBuses) {
			t.Errorf("%d: %v", i, err)
		}
	})
}

func TestText(t *testing.T) {
	const written = `address: 10000:e1:1f.7
root: 10000:e0
bus: "02"
id: 1234:51cd
class: "060400"
subsystem: 0000:0000
revision: "10"
numa: 0
link:
    speed: 2.5GT/s
    width: 1
`
	var f pci.Function
	if err := yaml.Unmarshal([]byte(written), &f); err != nil {
		t.Fatal(err)
	}
	if out, err := yaml.Marshal(f); err != nil || string(out) != written {
		t.Errorf("written back as\n%s%v", out, err)
	}
	for _, c := range [][2]string{{"10000:e1:1f.7", "0000:e1:20.0"}, {"10000:e1:1f.7", "0000:e1:1f.8"},
		{"10000:e1:1f.7", "010000:e1:1f.7"}, {"10000:e1:1f.7", "0000:E1:1f.7"}, {"10000:e0", "e0"}, {"10000:e0", "010000:e0"},
		{`"02"`, `"2"`}, {"1234:51cd", "1234:51cdf"}, {`"060400"`, `"0604"`}, {"2.5GT/s", "2.5 GT/s"}, {"2.5GT/s", "8.0GT/s"},
		{"numa: 0", "numa: 1024"}, {"numa: 0", "numa: 00"}, {"numa: 0", "numa: -1"}} {
		if err := yaml.Unmarshal([]byte(strings.Replace(written, c[0], c[1], 1)), &f); err == nil {
			t.Errorf("%s for %s is read", c[1], c[0])
		}
	}
}

// Listings may have as many functions together as one may, each counted once however many list it.
func TestJoinBounds(t *testing.T) {
	line := func(bus string) string { return "0000:" + bus + ":00.0 vendor=0xaaaa device=0x0001 class=0x020000\n" }
	two, other := read(t, line("01")+line("02")), read(t, line("02")+line("03"))
	defer pci.SetBounds(1<<10, 1<<10, 3)()
	if fs, err := pci.Join(two, other, two); err != nil || len(fs) != 3 {
		t.Errorf("%d functions, %v; want 3", len(fs), err)
	}
	if _, err := pci.Join(two, other, read(t, line("04"))); !errors.Is(err, pci.ErrMany) {
		t.Errorf("a function more: %v", err)
	}
}
