// SPDX-License-Identifier: BSD-3-Clause

package pci_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/pci"
)

// The listings of one invented machine: a root port with a switch, whose first port has a card of two functions and whose
// second is empty, and a second root with a lone endpoint.
const (
	functions = `0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400 numa=0 driver=pcieport root=pci0001:00
0001:01:00.0 vendor=0xbbbb device=0x0002 class=0x060400 numa=0 driver= root=pci0001:00
0001:02:00.0 vendor=0xbbbb device=0x0002 class=0x060400 numa=0 driver=pcieport root=pci0001:00
0001:02:01.0 vendor=0xbbbb device=0x0002 class=0x060400 numa=0 driver=pcieport root=pci0001:00
0001:03:00.0 vendor=0xcccc device=0x0003 class=0x020000 numa=0 driver=net root=pci0001:00
0001:03:00.1 vendor=0xcccc device=0x0003 class=0x020000 numa=0 driver=net root=pci0001:00
0001:80:00.0 vendor=0xdddd device=0x0004 class=0x010802 numa=-1 driver=nvme root=pci0001:80
`
	paths = `/sys/devices/pci0001:00/0001:00:00.0
/sys/devices/pci0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0/0001:03:00.0
/sys/devices/pci0001:00/0001:00:00.0/0001:01:00.0/0001:02:00.0/0001:03:00.1
/sys/devices/pci0001:00/0001:00:00.0/0001:01:00.0/0001:02:01.0
/sys/devices/pci0001:80/0001:80:00.0
`
	detailed = `0001:01:00.0 PCI bridge [0604]: Example Switch [Model [X]] [bbbb:0002] (rev a1) (prog-if 00 [Normal decode])
	Physical Slot: 3
	NUMA node: 0
	Bus: primary=01, secondary=02, subordinate=04, sec-latency=0
	Capabilities: [6c] Express (v2) Upstream Port, MSI 00
		LnkCap:	Port #0, Speed 32GT/s, Width x16, ASPM L1, Exit Latency L1 <4us
		LnkSta:	Speed 16GT/s (downgraded), Width x8 (downgraded)
		LnkCap2: Supported Link Speeds: 2.5-32GT/s, Crosslink-
		LnkSta2: Current De-emphasis Level: -6dB

0001:02:00.0 PCI bridge [0604]: Example Switch [bbbb:0002] (prog-if 00 [Normal decode])
	Bus: primary=02, secondary=03, subordinate=03, sec-latency=0

0001:02:01.0 PCI bridge [0604]: Example Switch [bbbb:0002] (prog-if 00 [Normal decode])
	Bus: primary=02, secondary=04, subordinate=04, sec-latency=0
	Capabilities: [6c] Express (v2) Downstream Port (Slot-), MSI 00
		LnkSta:	Speed unknown, Width x0

0001:03:00.0 Ethernet controller [0200]: Example Card [cccc:0003]
	Subsystem: Example Board [cccc:0103]
	Capabilities: [48] Vital Product Data
		Product Name: Example
		Read-only fields:
			[SN] Serial number: SYNTHETIC-1
	Kernel driver in use: net
`
)

func read(t *testing.T, text string) *pci.Listing {
	t.Helper()
	l, err := pci.Read(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// told is a function in one line, a fact that was not said left out.
func told(f *pci.Function) string {
	var out []string
	add := func(name string, said bool, v func() string) {
		if said {
			out = append(out, name+"="+v())
		}
	}
	add("root", f.Root != nil, func() string { return f.Root.String() })
	add("parent", f.Parent != nil, func() string { return f.Parent.String() })
	add("bus", f.Secondary != nil, func() string { return f.Secondary.String() })
	add("id", f.ID != nil, func() string { return f.ID.String() })
	add("class", f.Class != nil, func() string { return f.Class.String() })
	add("subsystem", f.Subsystem != nil, func() string { return f.Subsystem.String() })
	add("revision", f.Revision != nil, func() string { return f.Revision.String() })
	add("numa", f.NUMA != nil, func() string {
		v, _ := f.NUMA.MarshalYAML()
		return fmt.Sprint(v)
	})
	lanes := func(l *pci.Link) func() string {
		return func() string { return string(l.Speed) + "x" + strings.Repeat("|", l.Width) }
	}
	add("link", f.Link != nil, lanes(f.Link))
	add("max", f.MaxLink != nil, lanes(f.MaxLink))
	return f.Address.String() + " " + strings.Join(out, " ")
}

func wantTold(t *testing.T, fs []pci.Function, want ...string) {
	t.Helper()
	got := make([]string, len(fs))
	for i := range fs {
		got[i] = told(&fs[i])
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRead(t *testing.T) {
	t.Run("a line for each function", func(t *testing.T) {
		l := read(t, functions)
		if l.Form != pci.FormFunctions || len(l.Functions) != 7 {
			t.Fatalf("%s, %d functions", l.Form, len(l.Functions))
		}
		wantTold(t, l.Functions[5:], "0001:03:00.1 root=0001:00 id=cccc:0003 class=020000 numa=0",
			"0001:80:00.0 root=0001:80 id=dddd:0004 class=010802 numa=none")
	})
	t.Run("paths, each naming the bridges above its function", func(t *testing.T) {
		l := read(t, "/sys/devices/platform/x/pci0001:00/0001:00:00.0/0001:01:00.0\n\n"+
			"/sys/devices/pci0000:00/0000:00:0e.0/pci10000:e0/10000:e0:02.0/10000:e1:00.0\n")
		if l.Form != pci.FormPaths {
			t.Error(l.Form)
		}
		wantTold(t, l.Functions, "0001:00:00.0 root=0001:00", "0001:01:00.0 parent=0001:00:00.0",
			"0000:00:0e.0 root=0000:00", "10000:e0:02.0 root=10000:e0", "10000:e1:00.0 parent=10000:e0:02.0")
	})
	t.Run("all that find prints of /sys/devices, of which only the functions are read", func(t *testing.T) {
		l := read(t, "/sys/devices\n/sys/devices/system/node/node0\n/sys/devices/pci0000:00\n/sys/devices/pci0000:00/power\n"+
			"/sys/devices/pci0000:00/0000:00:01.0\n/sys/devices/pci0000:00/0000:00:01.0/0000:00:01.0:pcie001/uevent\n"+
			"/sys/devices/pci0000:00/0000:00:01.0/pci_bus/0000:01/device\n"+
			"/sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0/net/<redacted:4>/0000:09:00.0\n")
		wantTold(t, l.Functions, "0000:00:01.0 root=0000:00", "0000:01:00.0 parent=0000:00:01.0")
	})
	t.Run("what the sanitizer of in-band output writes", func(t *testing.T) {
		sanitized := func(name string) string {
			data, err := os.ReadFile(filepath.Join("..", "internal", "inband", "testdata", "want", name))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		fs := join(t, sanitized("lspci-vvv"), sanitized("sys-devices"))
		wantTold(t, fs[1:2], "0000:01:00.0 parent=0000:00:01.0 id=1234:7000 class=020000 subsystem=1234:7001 revision=02")
	})
	t.Run("lspci with its details", func(t *testing.T) {
		l := read(t, detailed)
		if l.Form != pci.FormLSPCI {
			t.Error(l.Form)
		}
		wantTold(t, l.Functions,
			"0001:01:00.0 bus=02 id=bbbb:0002 class=060400 revision=a1 numa=0 link=16GT/sx|||||||| max=32GT/sx||||||||||||||||",
			"0001:02:00.0 bus=03 id=bbbb:0002 class=060400 revision=00",
			"0001:02:01.0 bus=04 id=bbbb:0002 class=060400 revision=00 link=x",
			"0001:03:00.0 id=cccc:0003 class=020000 subsystem=cccc:0103 revision=00")
	})
	t.Run("lspci knows a function on a root's bus by bus 00, or by what it is", func(t *testing.T) {
		l := read(t, `00:01.0 System peripheral [0880]: Example [aaaa:0001]
	Latency: 0
40:01.0 PCI bridge [0604]: Example [aaaa:0002] (rev 04) (prog-if 00 [Normal decode])
	Bus: primary=40, secondary=00, subordinate=00, sec-latency=0
	Capabilities: [40] Express (v2) Root Port (Slot+), MSI 00
41:00.0 System peripheral [0880]: Example [aaaa:0003]
	Capabilities: [40 v1] Express Root Complex Integrated Endpoint, MSI 00
		LnkSta:	Speed 2.5GT/s (downgraded), Width x0 (downgraded)
`)
		wantTold(t, l.Functions, "0000:00:01.0 root=0000:00 id=aaaa:0001 class=088000 revision=00",
			"0000:40:01.0 root=0000:40 bus=00 id=aaaa:0002 class=060400 revision=04",
			"0000:41:00.0 root=0000:41 id=aaaa:0003 class=088000 revision=00 link=x")
	})
	t.Run("what lspci read as all ones, of a function off the bus, is not known", func(t *testing.T) {
		const head = "01:00.0 3D controller [0302]: Example [aaaa:0001] (rev ff)"
		l := read(t, head+" (prog-if ff)\n\t!!! Unknown header type 7f\n\tKernel driver in use: x\n"+
			strings.Replace(head, "00.0", "00.1", 1)+" (prog-if 01)\n\tLatency: 0\n"+
			strings.Replace(head, "00.0 3D controller [0302]", "00.2 Bridge [ffff]", 1)+
			"\n\t\tLnkSta:\tSpeed unknown, Width x63\n"+
			"01:00.3 3D controller [0302]: Example [aaaa:0001] (rev a1)\n\t!!! Unknown header type 7f\n"+
			"01:00.4 3D controller [0302]: Example [aaaa:0001] (rev a1) (prog-if ff)\n\tLatency: 0\n")
		wantTold(t, l.Functions, "0000:01:00.0 id=aaaa:0001", "0000:01:00.1 id=aaaa:0001 class=030201",
			"0000:01:00.2 id=aaaa:0001", "0000:01:00.3 id=aaaa:0001", "0000:01:00.4 id=aaaa:0001 revision=a1")
	})
	t.Run("an empty NUMA node, as of a kernel that tells of none, is not said", func(t *testing.T) {
		wantTold(t, read(t, "0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400 numa=\n").Functions,
			"0001:00:00.0 root=0001:00 id=aaaa:0001 class=060400")
	})
	t.Run("a line for a function on bus 00 says its root, and one on another bus does not", func(t *testing.T) {
		wantTold(t, read(t, "0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400\n"+
			"0001:01:00.0 vendor=0xaaaa device=0x0001 class=0x060400\n").Functions,
			"0001:00:00.0 root=0001:00 id=aaaa:0001 class=060400", "0001:01:00.0 id=aaaa:0001 class=060400")
	})
	t.Run("each file that sysfs has of a function, as it is there", func(t *testing.T) {
		wantTold(t, read(t, "0001:01:00.0 vendor=0xaaaa device=0x0001 class=0x060400 subsystem_vendor=0xbbbb "+
			"subsystem_device=0x0002 revision=0xa1 numa_node=-1 current_link_speed=16.0 GT/s PCIe "+
			"current_link_width=8 max_link_speed=32.0 GT/s PCIe "+
			"max_link_width=16 secondary_bus_number=96\n").Functions, "0001:01:00.0 bus=60 id=aaaa:0001 class=060400 "+
			"subsystem=bbbb:0002 revision=a1 numa=none link=16GT/sx|||||||| max=32GT/sx||||||||||||||||")
	})
	t.Run("a file that is not there is empty, and not said", func(t *testing.T) {
		wantTold(t, read(t, "0001:01:00.0 vendor=0xaaaa device=0x0001 class=0x020000 subsystem_vendor= subsystem_device= "+
			"revision= numa_node= current_link_speed= current_link_width= max_link_speed= max_link_width= "+
			"secondary_bus_number=\n").Functions, "0001:01:00.0 id=aaaa:0001 class=020000")
	})
	t.Run("a link is as lspci has it, whichever kernel wrote it", func(t *testing.T) {
		for _, c := range []struct{ speed, width, want string }{
			{"2.5 GT/s", "1", " link=2.5GT/sx|"},
			{"8 GT/s", "1", " link=8GT/sx|"},
			{"2.5 GT/s PCIe", "0", " link=x"}, // down
			{"Unknown", "0", " link=x"},
			{"Unknown", "2", " link=x||"},
			{"Unknown speed", "63", ""}, // all ones
			{"Unknown", "255", ""},      // the kernel's own word for a width it does not know
		} {
			got := read(t, "0001:01:00.0 vendor=0xaaaa device=0x0001 class=0x060400 current_link_speed="+c.speed+
				" current_link_width="+c.width+" secondary_bus_number=0\n").Functions
			wantTold(t, got, strings.Replace("0001:01:00.0 bus=00 id=aaaa:0001 class=060400", "class=060400",
				"class=060400"+c.want, 1))
		}
	})
	t.Run("a far bus read as all ones is not said", func(t *testing.T) {
		wantTold(t, read(t, "0001:01:00.0 vendor=0xaaaa device=0x0001 class=0x060400 secondary_bus_number=255\n").Functions,
			"0001:01:00.0 id=aaaa:0001 class=060400")
	})
	t.Run("the digest is that of the bytes", func(t *testing.T) {
		// echo /sys/devices/pci0000:00/0000:00:00.0 | sha256sum
		const want = "eedbb38c9356d870785d2312ccbb808bbe1b80a05b1e72989a90d9bdd11edc99"
		if got := read(t, "/sys/devices/pci0000:00/0000:00:00.0\n").SHA256; got != want {
			t.Error(got)
		}
	})
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("HUNTER2") }

func TestReadRefuses(t *testing.T) {
	const f = "0001:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400"
	const head = "00:01.0 System peripheral [0880]: Example [aaaa:0001]"
	for name, c := range map[string]struct {
		text string
		is   error
		line string
	}{
		"nothing":                       {"\n\n", pci.ErrForm, "line 3 "},
		"another form":                  {"\nHUNTER2\n", pci.ErrForm, "line 2 "},
		"a function twice":              {f + "\n" + f + "\n", pci.ErrTwice, "line 2 "},
		"a line of another form":        {f + "\n/sys/devices/pci0000:00/0000:00:00.0\n", pci.ErrMalformed, "line 2 "},
		"a key twice":                   {f + " numa=0 numa=0\n", pci.ErrMalformed, "line 1 "},
		"a word that is no key":         {f + " HUNTER2\n", pci.ErrMalformed, "line 1 "},
		"no class":                      {"0001:00:00.0 vendor=0xaaaa device=0x0001\n", pci.ErrMalformed, "line 1 "},
		"a number with no 0x":           {strings.Replace(f, "0xaaaa", "aaaa", 1) + "\n", pci.ErrMalformed, "line 1 "},
		"a node that is none":           {f + " numa=-2\n", pci.ErrMalformed, "line 1 "},
		"two nodes under two names":     {f + " numa=0 numa_node=1\n", pci.ErrMalformed, "line 1 "},
		"half a subsystem":              {f + " subsystem_vendor=0xaaaa\n", pci.ErrMalformed, "line 1 "},
		"a revision that is none":       {f + " revision=HUNTER2\n", pci.ErrMalformed, "line 1 "},
		"a speed with no width":         {f + " current_link_speed=8.0 GT/s PCIe\n", pci.ErrMalformed, "line 1 "},
		"a width with no speed":         {f + " max_link_width=8\n", pci.ErrMalformed, "line 1 "},
		"a speed with no unit":          {f + " current_link_speed=8.0 current_link_width=8\n", pci.ErrMalformed, "line 1 "},
		"a speed and more":              {f + " max_link_speed=8.0 GT/s HUNTER2 max_link_width=8\n", pci.ErrMalformed, "line 1 "},
		"a width of too many lanes":     {f + " max_link_speed=8.0 GT/s max_link_width=64\n", pci.ErrMalformed, "line 1 "},
		"a far bus in hexadecimal":      {f + " secondary_bus_number=0x01\n", pci.ErrMalformed, "line 1 "},
		"a far bus past the last":       {f + " secondary_bus_number=256\n", pci.ErrMalformed, "line 1 "},
		"a root that is none":           {f + " root=0001:00\n", pci.ErrMalformed, "line 1 "},
		"a domain with a zero too many": {"/sys/devices/pci0000:00/00000:00:00.0\n", pci.ErrMalformed, "line 1 "},
		"paths of no function":          {"/sys/devices\n/sys/devices/pci0000:00\n", pci.ErrForm, "line 2 "},
		"a path with no root":           {"/sys/devices/0000:00:00.0\n", pci.ErrMalformed, "line 1 "},
		"a line of no path":             {"/sys/devices/pci0000:00/0000:00:00.0\nHUNTER2\n", pci.ErrMalformed, "line 2 "},
		"a path with half a function":   {"/sys/devices/pci0000:00/0000:00:0G.0/net\n", pci.ErrMalformed, "line 1 "},
		"a function in two places": {"/sys/devices/pci0000:00/0000:00:00.0/0000:02:00.0\n" +
			"/sys/devices/pci0000:00/0000:00:01.0/0000:02:00.0\n", pci.ErrDiffer, "line 2 "},
		"lspci with names alone":    {"00:01.0 System peripheral: Example\n\tLatency: 0\n", pci.ErrNumbers, "line 1 "},
		"a subsystem by name alone": {head + "\n\tSubsystem: HUNTER2\n", pci.ErrNumbers, "line 2 "},
		"lspci with no details":     {head + "\n" + head + "\n", pci.ErrDetail, "line 2 "},
		"the last with no details": {head + "\n\tLatency: 0\n" + strings.Replace(head, "01.0", "02.0", 1) + "\n",
			pci.ErrDetail, "line 3 "},
		"lspci's function twice":     {head + "\n\tLatency: 0\n" + head + "\n", pci.ErrTwice, "line 3 "},
		"two nodes":                  {head + "\n\tNUMA node: 0\n\tNUMA node: 1\n", pci.ErrMalformed, "line 3 "},
		"a bus that is no number":    {head + "\n\tBus: primary=HUNTER2\n", pci.ErrMalformed, "line 2 "},
		"a link that is none":        {head + "\n\t\tLnkSta:\tSpeed HUNTER2\n", pci.ErrMalformed, "line 2 "},
		"a link of too many lanes":   {head + "\n\t\tLnkSta:\tSpeed 8GT/s, Width x64\n", pci.ErrMalformed, "line 2 "},
		"a line that is no function": {head + "\n\tLatency: 0\nHUNTER2\n", pci.ErrMalformed, "line 3 "},
		"a line too long":            {f + "\n" + strings.Repeat("HUNTER2 ", 10<<10), pci.ErrTooLarge, "line 2 "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pci.Read(strings.NewReader(c.text))
			if !errors.Is(err, c.is) || !strings.HasPrefix(err.Error(), c.line) || strings.Contains(err.Error(), "HUNTER2") {
				t.Errorf("err %v, want %q and %v", err, c.line, c.is)
			}
		})
	}
	t.Run("a source that fails", func(t *testing.T) {
		if _, err := pci.Read(failing{}); !errors.Is(err, pci.ErrRead) || strings.Contains(err.Error(), "HUNTER2") {
			t.Error(err)
		}
	})
	t.Run("a listing without end", func(t *testing.T) {
		defer pci.SetBounds(1<<10, 1<<8, 1<<10)()
		if _, err := pci.Read(endless{}); !errors.Is(err, pci.ErrTooLarge) {
			t.Error(err)
		}
	})
	t.Run("as many bytes and functions as are taken, and one more", func(t *testing.T) {
		defer pci.SetBounds(len(functions), 1<<10, 7)()
		read(t, functions)
		if _, err := pci.Read(strings.NewReader(functions + "\n")); !errors.Is(err, pci.ErrTooLarge) {
			t.Errorf("a byte more: %v", err)
		}
		pci.SetBounds(1<<20, 1<<10, 6)
		if _, err := pci.Read(strings.NewReader(functions)); !errors.Is(err, pci.ErrTooLarge) {
			t.Errorf("a function more: %v", err)
		}
	})
}

// endless is blank lines that never end.
type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '\n'
	}
	return len(p), nil
}
