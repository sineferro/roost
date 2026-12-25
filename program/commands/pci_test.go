// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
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
		"no listing":             {of(), 2, "a listing is required"},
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
