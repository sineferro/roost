// SPDX-License-Identifier: BSD-3-Clause

package pci_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/pci"
)

// seen is the functions of a computer, each given as its path from its root bus, its id, its class and what else sysfs has.
func seen(t *testing.T, text string) []pci.Function {
	t.Helper()
	var functions, paths strings.Builder
	for line := range strings.Lines(text) {
		f := strings.SplitN(strings.TrimSpace(line), " ", 4)
		vendor, device, _ := strings.Cut(f[1], ":")
		fmt.Fprintf(&functions, "%s vendor=0x%s device=0x%s class=0x%s",
			f[0][strings.LastIndex(f[0], "/")+1:], vendor, device, f[2])
		if len(f) > 3 {
			functions.WriteString(" " + f[3])
		}
		functions.WriteString("\n")
		paths.WriteString("/sys/devices/pci" + f[0] + "\n")
	}
	return join(t, functions.String(), paths.String())
}

// A server of three root ports, each with a root bus of its own, and the guest that is shown it.
const (
	server = `0001:00/0001:00:00.0 aaaa:0001 060400 revision=0x01
0001:00/0001:00:00.0/0001:01:00.0 bbbb:0002 060400
0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0 bbbb:0002 060400
0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0/0001:03:00.0 cccc:0003 020000
0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0/0001:03:00.1 cccc:0003 020000
0001:00/0001:00:00.0/0001:01:00.0/0001:02:01.0 bbbb:0002 060400
0002:00/0002:00:00.0 aaaa:0001 060400 revision=0x01
0002:00/0002:00:00.0/0002:01:00.0 dddd:0004 010802
0002:80/0002:80:00.0 aaaa:0001 060400 revision=0x01
0002:80/0002:80:00.0/0002:81:00.0 eeee:0005 030200 revision=0xa1
`
	own = `0000:00/0000:00:00.0 9999:0001 060000
0000:00/0000:00:08.0 9999:0002 060400
0000:00/0000:00:08.0/0000:01:00.0 9999:0003 020000
0000:00/0000:00:19.0 9999:0004 060000
`
	guest = own + `0000:09/0000:09:00.0 9999:0002 060400 revision=0x00
0000:09/0000:09:00.0/0000:0a:00.0 9999:0005 060400
0000:09/0000:09:00.0/0000:0a:00.0/0000:0b:00.0 9999:0006 060400
0000:09/0000:09:00.0/0000:0a:00.0/0000:0b:00.0/0000:0c:00.0 cccc:0003 020000
0000:09/0000:09:00.0/0000:0a:00.0/0000:0b:00.0/0000:0c:00.1 cccc:0003 020000
0000:09/0000:09:00.0/0000:0a:00.0/0000:0b:01.0 9999:0006 060400
0000:10/0000:10:00.0 9999:0002 060400 revision=0x01
0000:10/0000:10:00.0/0000:11:00.0 dddd:0004 010802
0000:18/0000:18:00.0 9999:0002 060400 revision=0x01
0000:18/0000:18:00.0/0000:19:00.0 eeee:0005 030200 revision=0xa1
`
)

// without is text with no line that holds part.
func without(text, part string) string {
	var out strings.Builder
	for line := range strings.Lines(text) {
		if !strings.Contains(line, part) {
			out.WriteString(line)
		}
	}
	return out.String()
}

func compared(t *testing.T, layout, there []pci.Function) *pci.Comparison {
	t.Helper()
	c, err := pci.Compare(layout, there, false)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func said(c *pci.Comparison) []string {
	var out []string
	for _, d := range c.Differences {
		out = append(out, d.String())
	}
	return out
}

func TestCompare(t *testing.T) {
	// Three roots of one domain, each a port with another device behind it.
	const three = `0000:40/0000:40:00.0 aaaa:0001 060400
0000:40/0000:40:00.0/0000:41:00.0 cccc:0003 020000
0000:60/0000:60:00.0 aaaa:0001 060400
0000:60/0000:60:00.0/0000:61:00.0 dddd:0004 010802
0000:80/0000:80:00.0 aaaa:0001 060400
0000:80/0000:80:00.0/0000:81:00.0 eeee:0005 030200
`
	for name, c := range map[string]struct {
		layout, there string
		found         int
		want          []string
	}{
		"the same computer": {server, server, 10, nil},
		"a card in another port is moved, and one there is none like is missing": {server,
			strings.ReplaceAll(without(server, "dddd"), "0001:02:00.0/0001:03", "0001:02:01.0/0001:03"), 9,
			[]string{"missing 0002:01:00.0", "moved 0001:03:00.0 at 0001:03:00.0", "moved 0001:03:00.1 at 0001:03:00.1"}},
		"another card in the place of one": {server, strings.Replace(server, "eeee:0005 030200 revision=0xa1",
			"eeee:0006 030000 revision=0xa2", 1), 10, []string{"id 0002:81:00.0 at 0002:81:00.0: eeee:0005 is eeee:0006",
			"class 0002:81:00.0 at 0002:81:00.0: 030200 is 030000", "revision 0002:81:00.0 at 0002:81:00.0: a1 is a2"}},
		"a bridge's numbers are as any other's": {server, strings.Replace(server, "0002:80:00.0 aaaa:0001 060400 revision=0x01",
			"0002:80:00.0 aaaa:0002 060400 revision=0x02", 1), 10, []string{
			"id 0002:80:00.0 at 0002:80:00.0: aaaa:0001 is aaaa:0002", "revision 0002:80:00.0 at 0002:80:00.0: 01 is 02"}},
		"a bridge that is no longer one": {server, strings.Replace(server,
			"0001:02:01.0 bbbb:0002 060400", "0001:02:01.0 bbbb:0002 088000", 1), 10,
			[]string{"class 0001:02:01.0 at 0001:02:01.0: 060400 is 088000"}},
		"a bridge is not looked for elsewhere": {server, strings.ReplaceAll(server, "0001:02:01.0", "0001:02:02.0"), 9,
			[]string{"missing 0001:02:01.0", "extra 0001:02:02.0"}},
		"what is new on bus 00 is extra": {"0000:00/0000:00:01.0 aaaa:0001 060400\n", "0000:00/0000:00:01.0 aaaa:0001 060400\n" +
			"0000:00/0000:00:02.0 aaaa:0002 060000\n", 1, []string{"extra 0000:00:02.0"}},
		"another device on bus 00 in the place of one": {"0000:00/0000:00:02.0 aaaa:0001 088000\n",
			"0000:00/0000:00:02.0 aaaa:0002 088000\n", 1, []string{"id 0000:00:02.0 at 0000:00:02.0: aaaa:0001 is aaaa:0002"}},
		"roots that keep their numbers, out of the order of the layout": {
			"0000:80/0000:80:01.0 aaaa:0001 060400 revision=0x01\n0001:00/0001:00:01.0 aaaa:0001 060400 revision=0x02\n",
			"0000:09/0000:09:01.0 aaaa:0001 060400 revision=0x02\n0000:80/0000:80:01.0 aaaa:0001 060400 revision=0x01\n",
			2, []string{"root 0001:00 is 0000:09"}},
		"roots whose numbers have all moved up to those of others": {three, strings.NewReplacer("0000:4", "0000:6",
			"0000:6", "0000:8", "0000:8", "0000:a").Replace(three), 6, []string{"root 0000:40 is 0000:60",
			"root 0000:60 is 0000:80", "root 0000:80 is 0000:a0"}},
		"a root of another number can be bus 0000:00": {"0001:00/0001:00:08.0 aaaa:0001 060400\n",
			"0000:00/0000:00:08.0 aaaa:0001 060400\n", 1, []string{"root 0001:00 is 0000:00"}},
		"roots that share only a place, with a bridge there on one alone, are not one": {
			"0001:00/0001:00:02.0 aaaa:0001 060400\n", "0001:00/0001:00:02.0 bbbb:0001 020000\n", 0,
			[]string{"missing 0001:00:02.0", "extra 0001:00:02.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := compared(t, seen(t, c.layout), seen(t, c.there))
			if s := said(got); !slices.Equal(s, c.want) || got.Found != c.found {
				t.Errorf("%d found, and\n%s\nwant %d and\n%s", got.Found, strings.Join(s, "\n"), c.found,
					strings.Join(c.want, "\n"))
			}
			if got.Own != nil || got.Guest != nil {
				t.Errorf("own %v and %v of what is no guest", got.Own, got.Guest)
			}
		})
	}
}

func TestCompareGuest(t *testing.T) {
	ownBus := []string{"0000:00:00.0", "0000:00:08.0", "0000:00:19.0", "0000:01:00.0"}
	const desk = `0000:00/0000:00:00.0 aaaa:0010 060000
0000:00/0000:00:01.0 aaaa:0001 060400
0000:00/0000:00:01.0/0000:01:00.0 cccc:0003 020000
0000:00/0000:00:02.0 aaaa:0011 0c0330
`
	for name, c := range map[string]struct {
		layout, there string
		found         int
		want          []string
		guest         map[string]int
		own           []string
	}{
		"its buses, its bridges and its own devices are no difference": {server, guest, 10, nil,
			map[string]int{"root": 3, "id": 6, "revision": 1}, ownBus},
		"without a root in the middle, what is on it is missing and the next is matched": {server, without(guest, "0000:10/"), 8,
			[]string{"missing 0002:00:00.0", "missing 0002:01:00.0"}, map[string]int{"root": 2, "id": 5, "revision": 1}, ownBus},
		"a root that the layout has not, before one that it has": {without(server, "0002:00/"), guest, 8,
			[]string{"extra 0000:10:00.0", "extra 0000:11:00.0"}, map[string]int{"root": 2, "id": 5, "revision": 1}, ownBus},
		"the numbers of what is no bridge, and the class of one that is": {
			"0000:40/0000:40:00.0 aaaa:0001 060400\n0000:40/0000:40:00.0/0000:41:00.0 cccc:0003 020000 revision=0x01\n",
			"0000:40/0000:40:00.0 aaaa:0001 060900\n0000:40/0000:40:00.0/0000:41:00.0 cccc:0004 020000 revision=0x02\n", 2,
			[]string{"id 0000:41:00.0 at 0000:41:00.0: cccc:0003 is cccc:0004",
				"class 0000:40:00.0 at 0000:40:00.0: 060400 is 060900",
				"revision 0000:41:00.0 at 0000:41:00.0: 01 is 02"}, nil, nil},
		"a card in the place of a switch, and the other way round": {
			"0000:40/0000:40:00.0 aaaa:0001 060400\n0000:40/0000:40:00.0/0000:41:00.0 bbbb:0002 060400\n" +
				"0000:40/0000:40:00.0/0000:41:00.1 cccc:0003 020000\n",
			"0000:40/0000:40:00.0 aaaa:0001 060400\n0000:40/0000:40:00.0/0000:41:00.0 cccc:0003 020000\n" +
				"0000:40/0000:40:00.0/0000:41:00.1 bbbb:0002 060400\n", 3,
			[]string{"id 0000:41:00.0 at 0000:41:00.0: bbbb:0002 is cccc:0003",
				"id 0000:41:00.1 at 0000:41:00.1: cccc:0003 is bbbb:0002",
				"class 0000:41:00.0 at 0000:41:00.0: 060400 is 020000",
				"class 0000:41:00.1 at 0000:41:00.1: 020000 is 060400"}, nil, nil},
		"where it has a device of its own on bus 00, the layout's is missing": {desk, strings.NewReplacer(
			"0000:00:00.0 aaaa:0010", "0000:00:00.0 9999:0001",
			"0000:00:02.0 aaaa:0011 0c0330", "0000:00:02.0 9999:0002 060400",
		).Replace(desk) + "0000:00/0000:00:02.0/0000:02:00.0 9999:0003 020000\n0000:00/0000:00:02.1 9999:0002 060400\n", 2,
			[]string{"missing 0000:00:00.0", "missing 0000:00:02.0"}, nil,
			[]string{"0000:00:00.0", "0000:00:02.0", "0000:00:02.1", "0000:02:00.0"}},
		"its own device is not one of the layout that is of the same id": {desk,
			strings.ReplaceAll(desk, "0000:00:02.0", "0000:00:1d.0"), 3, []string{"missing 0000:00:02.0"}, nil,
			[]string{"0000:00:1d.0"}},
		"what is new behind a port of the layout is not its own": {desk,
			desk + "0000:00/0000:00:01.0/0000:01:00.1 cccc:0009 020000\n", 4, []string{"extra 0000:01:00.1"}, nil, nil},
		"an empty port that stands for a function 0 which is none is its own": {
			"0001:00/0001:00:00.0 aaaa:0010 060000\n0001:00/0001:00:00.1 aaaa:0001 060400\n",
			"0000:09/0000:09:00.0 9999:0002 060400\n0000:09/0000:09:00.1 9999:0002 060400\n", 1,
			[]string{"missing 0001:00:00.0"}, map[string]int{"root": 1, "id": 1}, []string{"0000:09:00.0"}},
		"a port in the place of its host bridge is on another bus": {
			"0000:00/0000:00:00.0 aaaa:0001 060400\n0000:00/0000:00:08.0 aaaa:0001 060400\n",
			own + "0000:09/0000:09:00.0 9999:0002 060400\n0000:09/0000:09:08.0 9999:0002 060400\n", 2, nil,
			map[string]int{"root": 1, "id": 2}, ownBus},
		"a root of which it shows nothing is not its bus 00, though it has a port in the place of one": {
			"0000:00/0000:00:00.0 aaaa:0001 060400\n0000:00/0000:00:08.0 aaaa:0001 060400\n" +
				"0001:00/0001:00:08.0 aaaa:0001 060400\n",
			own, 0, []string{"missing 0000:00:00.0", "missing 0000:00:08.0", "missing 0001:00:08.0"}, nil, ownBus},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pci.Compare(seen(t, c.layout), seen(t, c.there), true)
			if err != nil {
				t.Fatal(err)
			}
			if s := said(got); !slices.Equal(s, c.want) || got.Found != c.found || !maps.Equal(got.Guest, c.guest) {
				t.Errorf("%d found, %v, and\n%s\nwant %d, %v, and\n%s", got.Found, got.Guest, strings.Join(s, "\n"), c.found,
					c.guest, strings.Join(c.want, "\n"))
			}
			var o []string
			for _, a := range got.Own {
				o = append(o, a.String())
			}
			if !slices.Equal(o, c.own) {
				t.Errorf("own %q, want %q", o, c.own)
			}
		})
	}
}

// A guest shows no link that is down, and none at all on bus 00, and the links of its ports go by what is behind them.
func TestCompareGuestLinks(t *testing.T) {
	links := func(link, most string) string {
		return " current_link_speed=" + link + " max_link_speed=" + most
	}
	const x4, x8, least, down = "8.0 GT/s current_link_width=4", "8.0 GT/s max_link_width=8", "2.5 GT/s current_link_width=1",
		"Unknown current_link_width=0"
	const port, card, inside = "0000:00/0000:00:01.0 aaaa:0001 060400", "0000:00/0000:00:01.0/0000:01:00.0 cccc:0003 020000",
		"0000:00/0000:00:02.0 cccc:0004 088000"
	for name, c := range map[string]struct {
		layout, there string
		want          []string
		guest         map[string]int
	}{
		"of a port, but for what it can be": {port + links(x4, x8), port + links(least, "8.0 GT/s max_link_width=16"),
			[]string{"maxLink 0000:00:01.0 at 0000:00:01.0: 8GT/s x8 is 8GT/s x16"}, map[string]int{"link": 1}},
		"of a card whose link is down": {port + "\n" + card + links(down, x8), port + "\n" + card + links(least, x8), nil,
			map[string]int{"link": 1}},
		"of a card that can have none": {port + "\n" + card + links(least, "Unknown max_link_width=0"),
			port + "\n" + card + links(least, x8), []string{"maxLink 0000:01:00.0 at 0000:01:00.0: down is 8GT/s x8"}, nil},
		"of what is on bus 00": {inside + links(x4, x8), inside + links(down, "Unknown max_link_width=255"), nil,
			map[string]int{"link": 1}},
		"of a card, another than the layout's": {port + "\n" + card + links(x4, x8), port + "\n" + card + links(least,
			"8.0 GT/s max_link_width=4"), []string{"link 0000:01:00.0 at 0000:01:00.0: 8GT/s x4 is 2.5GT/s x1",
			"maxLink 0000:01:00.0 at 0000:01:00.0: 8GT/s x8 is 8GT/s x4"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pci.Compare(seen(t, c.layout), seen(t, c.there), true)
			if err != nil {
				t.Fatal(err)
			}
			if s := said(got); !slices.Equal(s, c.want) || !maps.Equal(got.Guest, c.guest) {
				t.Errorf("%q, %v; want %q, %v", s, got.Guest, c.want, c.guest)
			}
		})
	}
}

// A layout's file may have its functions in any order, and no far bus.
func TestCompareWithAnyFile(t *testing.T) {
	layout := seen(t, server)
	slices.Reverse(layout)
	for i := range layout {
		layout[i].Secondary = nil
	}
	if got := compared(t, layout, seen(t, server)); got.Found != 10 || got.Unplaced != 0 || len(got.Differences) != 0 {
		t.Errorf("%d found, %q", got.Found, said(got))
	}
}

// Virtual functions that go past their card's bus have the device and function numbers of others on it.
func TestCompareVirtualFunctions(t *testing.T) {
	card := func(far, more string) string {
		return strings.NewReplacer("F", far, "M", more).Replace(
			`0000:00/0000:00:01.0 aaaa:0001 060400 secondary_bus_number=F
0000:00/0000:00:01.0/0000:0F:00.0 cccc:0003 020000
0000:00/0000:00:01.0/0000:0F:00.1 cccc:0004 020000
0000:00/0000:00:01.0/0000:0M:00.0 cccc:0004 020000
0000:00/0000:00:01.0/0000:0M:00.1 cccc:0004 020000
`)
	}
	layout := seen(t, card("2", "3"))
	for name, c := range map[string]struct {
		there string
		found int
		want  []string
	}{
		"the same":         {card("2", "3"), 5, nil},
		"at later buses":   {card("5", "6"), 5, nil},
		"one that is gone": {without(card("2", "3"), "03:00.0"), 4, []string{"missing 0000:03:00.0"}},
		"all that is on the bus that the bridge has": {without(card("2", "3"), "0000:02:"), 3,
			[]string{"missing 0000:02:00.0", "missing 0000:02:00.1"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := compared(t, layout, seen(t, c.there)); got.Found != c.found || !slices.Equal(said(got), c.want) {
				t.Errorf("%d found, %q; want %d, %q", got.Found, said(got), c.found, c.want)
			}
		})
	}
}

// Lines for each function alone say where a card is, by the far buses of the bridges on bus 00.
func TestCompareFunctionsAlone(t *testing.T) {
	const layout = `0000:00:01.0 vendor=0xaaaa device=0x0001 class=0x060400 secondary_bus_number=1
0000:00:02.0 vendor=0xaaaa device=0x0001 class=0x060400 secondary_bus_number=2
0000:00:1f.0 vendor=0xaaaa device=0x0002 class=0x060100
0000:01:00.0 vendor=0xcccc device=0x0003 class=0x020000
`
	got := compared(t, join(t, layout), join(t, strings.NewReplacer("0000:01:00.0", "0000:02:00.0", "0000:00:1f.0",
		"0000:00:1e.0").Replace(layout)))
	if s := said(got); !slices.Equal(s, []string{"moved 0000:00:1f.0 at 0000:00:1e.0", "moved 0000:01:00.0 at 0000:02:00.0"}) ||
		got.Unplaced != 0 {
		t.Errorf("%q, %d of no place", s, got.Unplaced)
	}
}

func TestCompareFacts(t *testing.T) {
	const at = "0001:00/0001:00:00.0 aaaa:0001 020000 "
	link := func(speed, width string) string {
		return "current_link_speed=" + speed + " current_link_width=" + width
	}
	for name, c := range map[string]struct {
		layout, there string
		want          []string
		unsaid        map[string]int
	}{
		"a fact that one side alone has is no difference, and is counted": {
			"revision=0x01 subsystem_vendor=0xaaaa subsystem_device=0x0002",
			"max_link_speed=8.0 GT/s max_link_width=1", nil, map[string]int{"revision": 1, "subsystem": 1, "maxLink": 1}},
		"a subsystem": {"subsystem_vendor=0xaaaa subsystem_device=0x0002", "subsystem_vendor=0x0000 subsystem_device=0x0000",
			[]string{"subsystem 0001:00:00.0 at 0001:00:00.0: aaaa:0002 is 0000:0000"}, nil},
		"the lanes and the speed": {link("8.0 GT/s", "4") + " max_link_speed=8.0 GT/s max_link_width=8",
			link("Unknown", "0") + " max_link_speed=16.0 GT/s max_link_width=8", []string{
				"link 0001:00:00.0 at 0001:00:00.0: 8GT/s x4 is down",
				"maxLink 0001:00:00.0 at 0001:00:00.0: 8GT/s x8 is 16GT/s x8"}, nil},
		"a speed that one side does not know": {link("Unknown", "4"), link("8.0 GT/s", "4"), nil, map[string]int{"link": 1}},
		"lanes, where a speed is not known": {link("Unknown", "4"), link("8.0 GT/s", "2"),
			[]string{"link 0001:00:00.0 at 0001:00:00.0: x4 is 8GT/s x2"}, nil},
		"a node is the running system's": {"numa=0", "numa=1", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := compared(t, seen(t, at+c.layout), seen(t, at+c.there))
			if s := said(got); !slices.Equal(s, c.want) || !maps.Equal(got.Unsaid, c.unsaid) {
				t.Errorf("%q, unsaid %v; want %q, %v", s, got.Unsaid, c.want, c.unsaid)
			}
		})
	}
}

// Functions whose place one side does not say are found by what they are.
func TestCompareUnplaced(t *testing.T) {
	const roots = `0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400 root=pci0001:00
0001:05:00.0 vendor=0xaaaa device=0x0001 class=0x060400 root=pci0001:00
0001:06:00.0 vendor=0xcccc device=0x0003 class=0x020000 root=pci0001:00
0001:07:00.0 vendor=0xdddd device=0x0004 class=0x010802 root=pci0001:00
`
	layout := join(t, roots)
	t.Run("in the layout: a bridge is not judged unless at its address, and another function is missing", func(t *testing.T) {
		got := compared(t, layout, seen(t, "0000:09/0000:09:00.0 aaaa:0001 060400\n"+
			"0000:09/0000:09:00.0/0000:0a:00.0 cccc:0003 020000\n"))
		if s := said(got); !slices.Equal(s, []string{"missing 0001:07:00.0", "root 0001:00 is 0000:09"}) || got.Found != 2 ||
			got.Unplaced != 2 {
			t.Errorf("%q, %+v", s, got)
		}
		got = compared(t, layout, seen(t, `0001:00/0001:00:00.0 aaaa:0001 060400
0001:00/0001:00:01.0 aaaa:0001 060400
0001:00/0001:00:01.0/0001:05:00.0 aaaa:0001 060400
`))
		if s := said(got); !slices.Equal(s, []string{"missing 0001:06:00.0", "missing 0001:07:00.0", "extra 0001:00:01.0"}) ||
			got.Found != 2 || got.Unplaced != 1 {
			t.Errorf("%q, %+v", s, got)
		}
	})
	t.Run("in both, with no id, as in a path of a function on another bus than its root's, behind no bridge", func(t *testing.T) {
		got := compared(t, layout, join(t, "/sys/devices/pci0001:00/0001:00:00.0\n/sys/devices/pci0001:00/0001:05:00.0\n"+
			"/sys/devices/pci0001:00/0001:06:00.0\n/sys/devices/pci0001:00/0001:07:00.0\n"))
		if len(got.Differences) != 0 || got.Found != 4 || got.Unplaced != 3 {
			t.Errorf("%q, %+v", said(got), got)
		}
	})
	t.Run("in the listings: a bridge is refused, unless it is at its address, and another function is not", func(t *testing.T) {
		if got := compared(t, layout, layout); len(got.Differences) != 0 || got.Unplaced != 3 || got.Found != 4 {
			t.Errorf("%q, %+v", said(got), got)
		}
		got := compared(t, layout, join(t, roots+"0001:09:00.0 vendor=0xeeee device=0x0005 class=0x020000 root=pci0001:00\n"))
		if s := said(got); !slices.Equal(s, []string{"extra 0001:09:00.0"}) {
			t.Errorf("%q", s)
		}
		for at, other := range map[string]string{"0001:08": strings.Replace(roots, "0001:05", "0001:08", 1),
			"0001:05": strings.Replace(roots, "0001:05:00.0 vendor=0xaaaa", "0001:05:00.0 vendor=0xeeee", 1)} {
			_, err := pci.Compare(layout, join(t, other), false)
			if !errors.Is(err, pci.ErrUnplaced) || !strings.HasPrefix(err.Error(), "function "+at+":00.0: ") {
				t.Error(err)
			}
		}
	})
}

func TestCompareRefusesTooManyRoots(t *testing.T) {
	roots := func(n int) []pci.Function {
		var fs []pci.Function
		for i := range n {
			a := pci.Address{Domain: uint32(i)} //nolint:gosec // few
			on := a.On()
			fs = append(fs, pci.Function{Address: a, Root: &on})
		}
		return fs
	}
	if got := compared(t, roots(1024), roots(1024)); got.Found != 1024 {
		t.Errorf("%+v", got)
	}
	if _, err := pci.Compare(roots(1), roots(1025), false); !errors.Is(err, pci.ErrRoots) {
		t.Error(err)
	}
}
