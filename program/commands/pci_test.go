// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/testkit"
)

func TestPCI(t *testing.T) {
	dir := t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	file := func(name, body string) string {
		testkit.Must(t, os.MkdirAll(filepath.Dir(in(name)), 0o750))
		testkit.Must(t, os.WriteFile(in(name), []byte(body), 0o600))
		return in(name)
	}
	file("r/roost.yaml", "apiVersion: roost/v1\nkind: Roost\n")
	file("r/platforms/p1/hardware.yaml", "apiVersion: roost/v1\nkind: Hardware\ncomputers: {host: {}}\n"+
		"components: {card: {kind: nic}, bios: {kind: bios, firmware: [fw, me]}}\n")
	all := file("all", "0000:00:00.0 vendor=0xaaaa device=0x0001 class=0x060400 numa=0 driver= root=pci0000:00\n"+
		"0000:01:00.0 vendor=0xbbbb device=0x0002 class=0x020000 numa=0 driver= root=pci0000:00\n")
	paths := file("paths", "/sys/devices/pci0000:00/0000:00:00.0/0000:01:00.0\n")
	bad := file("bad", "HUNTER2\n")
	run := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := Run(context.Background(), append([]string{"roost", "pci", "--platform", "p1"}, args...),
			[]string{"TYTO_ROOST=" + in("r")}, nil, &out, &errs)
		return code, out.String(), errs.String()
	}
	of := func(args ...string) []string {
		return append([]string{"--computer", "host", "--name", "a", "--from", "an invented machine"}, args...)
	}
	const written = "platforms/p1/pci/host/a.yaml\n"
	body := func() string {
		data, err := os.ReadFile(in("r/platforms/p1/pci/host/a.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	refused := func(t *testing.T, args []string, code int, want string) {
		t.Helper()
		if got, out, errs := run(args...); got != code || out != "" || errs != "tyto roost pci: "+want+"\n" {
			t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", got, out, errs, code, want)
		}
	}
	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no listing":             {of(), 2, "a listing is required, and at most 16 are taken"},
		"a listing not there":    {of(all, in("HUNTER2")), 2, "listing 2 cannot be opened"},
		"a listing that is none": {of(all, bad), 4, "listing 2: line 1 is no listing of a form that is read"},
		"a directory":            {of(dir), 2, "listing 1: line 1 cannot be read"},
		"paths alone":            {of(paths), 4, "a function with no id or no class"},
		"a function off the bus": {of(all, file("off",
			"02:00.0 3D controller [0302]: Example [aaaa:0001] (rev ff) (prog-if ff)\n"+
				"\t!!! Unknown header type 7f\n")), 4,
			"function 0000:02:00.0 read as all ones, as one that is off the bus does, and no " +
				"other listing gives its class"},
		"listings that disagree": {of(all, file("other", "0000:01:00.0 vendor=0xbbbb device=0x0003 class=0x020000\n")), 4,
			"function 0000:01:00.0: the listings disagree on its id"},
		"firmware given twice": {of("--firmware", "bios.fw=1,bios.fw=2", all), 2,
			"--firmware is <kind>[/<class>].<firmware>=<version>, with commas between, and none twice"},
		"firmware with no value": {of("--firmware", "HUNTER2", all), 2,
			"--firmware is <kind>[/<class>].<firmware>=<version>, with commas between, and none twice"},
		"parts that are no parts": {of("--parts", "HUNTER2=x", all), 2,
			"--parts is <address>=<component>, with commas between, and no address twice"},
		"a part of no function": {of("--parts", "0000:09:00.0=card", all), 4, "a part of a function that no listing has"},
		"a name that is no id":  {of("--name", "a/b", all), 4, "platforms/p1/pci has a name that is no id"},
		"no such tree":          {of("--platform", "p2", all), 4, "platforms names a platform tree the roost does not have"},
		"no such computer": {of("--computer", "node", all), 4, "platforms/p1: platform: pci/node/a.yaml names something that " +
			"does not exist: a computer the hardware does not have"},
		"no such component": {of("--parts", "0000:01:00.0=gpu", all), 4, "platforms/p1: platform: pci/host/a.yaml names " +
			"something that does not exist: /functions/1/part: no component of the hardware"},
	} {
		t.Run(name, func(t *testing.T) { refused(t, c.args, c.code, c.want) })
	}
	if _, err := os.Stat(in("r/platforms/p1/pci")); err == nil {
		t.Fatal("a refused run wrote something")
	}
	t.Run("what the listings do not say is said, in the file and on standard output", func(t *testing.T) {
		code, out, errs := run(of(all)...)
		const want = written +
			"2 functions; unsaid: parent of 1, bus of 1, subsystem of 2, revision of 2, link of 2, maxLink of 2\n"
		if code != 0 || out != want || errs != "" {
			t.Errorf("exit %d, stdout %q, stderr %q; want 0 and %q", code, out, errs, want)
		}
		if !strings.Contains(body(), "unsaid: [parent, ") {
			t.Error(body())
		}
	})
	t.Run("a layout that is there is replaced only when told", func(t *testing.T) {
		before := body()
		more := of("--firmware", "bios.fw=1, 2,bios.me=3", "--parts", "0000:01:00.0=card", all, paths)
		refused(t, more, 4, "platforms/p1/pci/host/a.yaml is there already; --replace writes it anew")
		if body() != before {
			t.Error("it is changed")
		}
		if code, _, errs := run(append([]string{"--replace"}, more...)...); code != 0 {
			t.Fatalf("exit %d, %q", code, errs)
		}
		if got := body(); !strings.Contains(got, `parent: "0000:00:00.0"`) || !strings.Contains(got, "part: card") ||
			!strings.Contains(got, "bios.fw: 1, 2\n    bios.me: \"3\"\n") || !strings.Contains(got,
			"from: an invented machine\n") {
			t.Error(got)
		}
	})
	t.Run("a second that would be for the same firmware is not written", func(t *testing.T) {
		refused(t, of("--name", "b", all), 4, "platforms/p1: platform: pci/host/b.yaml is not valid platform data: "+
			"two layouts of a computer that one bundle could have")
		es, err := os.ReadDir(in("r/platforms/p1/pci/host"))
		if err != nil || len(es) != 1 {
			t.Errorf("%v, %v; want the one layout and nothing beside it", es, err)
		}
	})
	t.Run("the file is one that a load takes", func(t *testing.T) {
		if err := platform.CheckPCILayout(os.DirFS(in("r/platforms/p1")), "host", "a", []byte(body())); err != nil {
			t.Error(err)
		}
	})
}

// A layout of a card whose virtual functions go past its bus is one that a check of the roost takes, and its own listings show.
func TestPCIVirtualFunctions(t *testing.T) {
	dir := authortest.Roost(t, "plain", "cap")
	functions := "0000:00:01.0 vendor=0xaaaa device=0x0001 class=0x060400\n"
	paths := "/sys/devices/pci0000:00/0000:00:01.0\n"
	for i := range 0x102 {
		at := fmt.Sprintf("0000:%02x:%02x.%x", 1+i>>8, i>>3&0x1f, i&7)
		functions += at + " vendor=0xbbbb device=0x0002 class=0x020000\n"
		paths += "/sys/devices/pci0000:00/0000:00:01.0/" + at + "\n"
	}
	listings := []string{filepath.Join(t.TempDir(), "functions"), filepath.Join(t.TempDir(), "paths")}
	testkit.Must(t, os.WriteFile(listings[0], []byte(functions), 0o600))
	testkit.Must(t, os.WriteFile(listings[1], []byte(paths), 0o600))
	of := []string{"roost", "pci", "--roost", dir, "--platform", "scaf", "--computer", "host"}
	for _, args := range [][]string{
		{"roost", "scaffold", "--roost", dir, "--capture", "cap", "--platform", "scaf"},
		slices.Concat(of, []string{"--name", "a", "--from", "an invented machine"}, listings),
		{"roost", "check", dir},
	} {
		if code, _, stderr := run(args); code != 0 {
			t.Fatalf("%s: exit %d, %s", args[1], code, stderr)
		}
	}
	code, out, _ := run(slices.Concat(of, []string{"--against", "a"}, listings))
	if code != 0 || !strings.Contains(out, "\n259 functions, 259 found: same\n") {
		t.Errorf("exit %d, %s", code, out)
	}
}

// pciCard is the listing of a root port, of the id given, on the root bus given, with a card of n functions behind it.
func pciCard(domain, port string, n int, more string) string {
	out := domain + ":00:00.0 vendor=0xaaaa device=0x" + port + " class=0x060400 secondary_bus_number=1 root=pci" +
		domain + ":00\n"
	for i := range n {
		out += fmt.Sprintf("%s:01:%02x.%x vendor=0xbbbb device=0x0002 class=0x020000%s\n", domain, i/8, i%8, more)
	}
	return out
}

func TestPCIAgainst(t *testing.T) {
	dir := t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	file := func(name, body string) string {
		testkit.Must(t, os.MkdirAll(filepath.Dir(in(name)), 0o750))
		testkit.Must(t, os.WriteFile(in(name), []byte(body), 0o600))
		return in(name)
	}
	file("r/roost.yaml", "apiVersion: roost/v1\nkind: Roost\n")
	file("r/platforms/p1/hardware.yaml", "apiVersion: roost/v1\nkind: Hardware\ncomputers: {host: {}}\ncomponents: {}\n")
	run := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := Run(context.Background(), append([]string{"roost", "pci", "--platform", "p1", "--computer", "host"}, args...),
			[]string{"TYTO_ROOST=" + in("r")}, nil, &out, &errs)
		return code, out.String(), errs.String()
	}
	made := file("made", pciCard("0001", "0001", 2, " revision=0x01"))
	if code, _, errs := run("--name", "a", "--from", "an invented machine", made); code != 0 {
		t.Fatal(errs)
	}
	const differs = "tyto roost pci: the listings differ from the layout\n"
	there := pciCard("0002", "0009", 2, "") + "0000:00:00.0 vendor=0xcccc device=0x0001 class=0x060000 root=pci0000:00\n"
	for name, c := range map[string]struct {
		there string
		guest bool
		code  int
		out   string
		errs  string
	}{
		"the computer itself": {pciCard("0001", "0001", 2, " revision=0x01"), false, 0, "3 functions, 3 found: same\n", ""},
		"a guest: what is its own is told, and does not change the exit": {there, true, 0, "3 functions, 3 found: same\n" +
			"own 0000:00:00.0\notherwise in any guest: root 1, id 1\nnot compared: revision of 2\n", ""},
		"the same, not said to be a guest": {there, false, 10, "3 functions, 3 found: extra 1, root 1, id 1\n" +
			"extra 0000:00:00.0\nroot 0001:00 is 0002:00\nid 0001:00:00.0 at 0002:00:00.0: aaaa:0001 is aaaa:0009\n" +
			"not compared: revision of 2\n", differs},
		"a function whose place is not said": {strings.Replace(pciCard("0001", "0001", 2, " revision=0x01"),
			"secondary_bus_number=1 ", "", 1), false, 0, "3 functions, 3 found: same\nnot compared: place of 2\n", ""},
		"a guest that differs": {pciCard("0002", "0009", 1, " revision=0x02"), true, 10,
			"3 functions, 2 found: missing 1, revision 1\nmissing 0001:01:00.1\n" +
				"revision 0001:01:00.0 at 0002:01:00.0: 01 is 02\notherwise in any guest: root 1, id 1\n", differs},
	} {
		t.Run(name, func(t *testing.T) {
			code, out, errs := run("--against", "a", fmt.Sprintf("--guest=%t", c.guest), file("there", c.there))
			if code != c.code || out != "platforms/p1/pci/host/a.yaml\n"+c.out || errs != c.errs {
				t.Errorf("exit %d\n%s%s\nwant %d\n%s%s", code, out, errs, c.code, c.out, c.errs)
			}
		})
	}
	t.Run("no class has more than twenty lines, nor has what is the guest's own", func(t *testing.T) {
		many := pciCard("0001", "0001", 23, " revision=0x01")
		for i := range 21 {
			many += fmt.Sprintf("0000:00:%02x.0 vendor=0xcccc device=0x0001 class=0x060000 root=pci0000:00\n", i)
		}
		_, out, _ := run("--against", "a", "--guest", file("there", many))
		if strings.Count(out, "\nextra ") != 20 || !strings.Contains(out, "\nextra: 1 more\n") ||
			strings.Count(out, "\nown ") != 20 || !strings.HasSuffix(out, "\nown: 1 more\n") {
			t.Error(out)
		}
	})
	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"a flag of what is written": {[]string{"--against", "a", "--replace", made}, 2,
			"--replace is not for --against, which writes nothing"},
		"a guest, and no layout": {[]string{"--guest", "--name", "b", "--from", "an invented machine", made}, 2,
			"--guest is for --against alone"},
		"no name": {[]string{"--against", "", made}, 2,
			"--against names a layout, and --platform and --computer are required"},
		"more listings than are taken": {append([]string{"--against", "a"}, slices.Repeat([]string{made}, 17)...), 2,
			"a listing is required, and at most 16 are taken"},
		"listings that disagree": {[]string{"--against", "a", made, file("other", pciCard("0001", "0002", 0, ""))}, 4,
			"function 0001:00:00.0: the listings disagree on its id"},
		"a layout there is none of": {[]string{"--against", "b", made}, 4,
			"platforms/p1: platform: pci/host/b.yaml is missing"},
		"a name that is no id": {[]string{"--against", "../a", made}, 4, "platforms/p1/pci has a name that is no id"},
		"a bridge of no place": {[]string{"--against", "a", file("lost",
			"0001:09:00.0 vendor=0xaaaa device=0x0009 class=0x060400\n")}, 4,
			"function 0001:09:00.0: a bridge of which no listing says where it is: list the paths too"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, out, errs := run(c.args...); code != c.code || out != "" || errs != "tyto roost pci: "+c.want+"\n" {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, out, errs, c.code, c.want)
			}
		})
	}
}

// What the guide shows of its two comparisons is what the command prints for a server and a guest that fit its words.
func TestPCIGuideExamples(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "guides", "characterize.md"))
	testkit.Must(t, err)
	type function struct{ path, vendor, class, revision string }
	const port = "060400"
	server := []function{{"/00/00:00.0", "aaaa", "060000", "01"}, {"/00/00:01.0", "aaaa", port, "01"},
		{"/00/00:01.0/01:00.0", "aaaa", "010802", "01"}, {"/20/20:01.0", "aaaa", port, "01"},
		{"/20/20:01.0/21:00.0", "bbbb", "020000", "01"}, {"/20/20:01.0/21:00.1", "bbbb", "020000", "01"},
		{"/40/40:01.0", "aaaa", port, "01"}, {"/40/40:01.0/41:00.0", "cccc", port, "01"},
		{"/60/60:01.0", "aaaa", port, "01"}, {"/60/60:01.0/61:00.0", "bbbb", "020000", "01"},
		{"/60/60:02.0", "aaaa", port, "01"}, {"/60/60:02.0/62:00.0", "dddd", "0c0330", "01"}}
	for i := range 3 {
		down := fmt.Sprintf("/40/40:01.0/41:00.0/42:%02x.0", i)
		server = append(server, function{down, "cccc", port, "01"})
		for f := range 3 {
			server = append(server, function{fmt.Sprintf("%s/%x:00.%d", down, 0x43+i, f), "eeee", "030200", "01"})
		}
	}
	repaired := slices.DeleteFunc(slices.Clone(server), func(f function) bool { return strings.HasSuffix(f.path, "61:00.0") })
	repaired[slices.IndexFunc(repaired, func(f function) bool { return f.path == "/40/40:01.0" })].revision = "02"
	guest := []function{{"/00/00:00.0", "9999", "060000", "00"}, {"/00/00:1f.0", "9999", "060100", "00"}}
	for _, f := range server {
		if f.class == port {
			f.vendor, f.revision = "9999", "00"
		} else if strings.HasPrefix(f.path, "/00/") {
			continue
		}
		f.path = strings.NewReplacer("/2", "/a", "/4", "/c", "/6", "/e").Replace(f.path)
		guest = append(guest, f)
	}
	dir := t.TempDir()
	file := func(name, body string) string {
		testkit.Must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750))
		testkit.Must(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
		return filepath.Join(dir, name)
	}
	file("r/roost.yaml", "apiVersion: roost/v1\nkind: Roost\n")
	file("r/platforms/p1/hardware.yaml", "apiVersion: roost/v1\nkind: Hardware\ncomputers: {host: {}}\ncomponents: {}\n")
	pci := func(fs []function, args ...string) (int, string) {
		var functions, paths strings.Builder
		for _, f := range fs {
			fmt.Fprintf(&functions, "0000:%s vendor=0x%s device=0x0001 class=0x%s revision=0x%s\n",
				f.path[strings.LastIndex(f.path, "/")+1:], f.vendor, f.class, f.revision)
			paths.WriteString("/sys/devices/pci0000:" + strings.ReplaceAll(f.path[1:], "/", "/0000:") + "\n")
		}
		code, stdout, _ := run(slices.Concat([]string{"roost", "pci", "--roost", filepath.Join(dir, "r"), "--platform", "p1",
			"--computer", "host"}, args, []string{file("functions", functions.String()), file("paths", paths.String())}))
		return code, stdout
	}
	if code, _ := pci(server, "--name", "L1", "--from", "an invented server"); code != 0 {
		t.Fatalf("the layout: exit %d", code)
	}
	for name, c := range map[string]struct {
		there []function
		args  []string
	}{
		"the server after a repair": {repaired, []string{"--against", "L1"}},
		"a guest":                   {guest, []string{"--against", "L1", "--guest"}},
	} {
		t.Run(name, func(t *testing.T) {
			if code, out := pci(c.there, c.args...); code != 10 || !strings.Contains(string(guide), "```\n"+out+"```\n") {
				t.Errorf("exit %d, and the guide does not show\n%s", code, out)
			}
		})
	}
}
