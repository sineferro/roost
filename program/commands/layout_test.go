// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/update"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
)

const testRoost = "../../testing/roost"

// layoutOf is what tyto roost layout prints of a place in the test roost.
func layoutOf(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := Main(append([]string{"roost", "layout", "--roost", testRoost}, args...), &stdout, &stderr); code != 0 ||
		stderr.Len() > 0 {
		t.Fatalf("layout %q: exit %d, stderr %q", args, code, stderr.String())
	}
	return stdout.String()
}

func TestLayoutGolden(t *testing.T) {
	for _, place := range []string{"platforms/liquid-tray", "racks/liquid-rack", "racks/door-rack", "halls/mixed",
		"racks/sealed-own-rack", "halls/sealed"} {
		for ext, args := range map[string][]string{".txt": {place}, ".json": {"--json", place}} {
			got, file := layoutOf(t, args...), filepath.Join("testdata/layout", filepath.Base(place)+ext)
			if update.Asked() {
				testkit.Must(t, os.MkdirAll(filepath.Dir(file), 0o755))
				testkit.Must(t, os.WriteFile(file, []byte(got), 0o644))
			}
			want, err := os.ReadFile(file)
			if err != nil || got != string(want) {
				t.Errorf("%s is not what %s holds: if the change is meant, rerun with -update", place, file)
			}
		}
	}
}

// A program that is not in Go has the whole of a hall from this command alone.
func TestLayoutJSON(t *testing.T) {
	var h layoutfile.Hall
	testkit.Must(t, json.Unmarshal([]byte(layoutOf(t, "--json", "halls/pod")), &h))
	machines := 0
	for _, s := range h.Stands {
		var k layoutfile.Rack
		testkit.Must(t, json.Unmarshal([]byte(layoutOf(t, "--json", "racks/"+s.Rack)), &k))
		machines += len(k.Spots)
	}
	var m layoutfile.Machine
	testkit.Must(t, json.Unmarshal([]byte(layoutOf(t, "--json", "platforms/gpu-node")), &m))
	if len(h.Stands) != 32 || machines != 192 || len(m.Parts) != 44 {
		t.Errorf("%d racks, %d machines and a server of %d parts, want 32, 192 and 44", len(h.Stands), machines, len(m.Parts))
	}
}

func TestLayoutRefused(t *testing.T) {
	const which = "layout takes one place, as platforms/NAME, racks/NAME or halls/NAME\n"
	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"nothing":         {nil, 2, which},
		"no kind":         {[]string{"pod"}, 2, which},
		"another kind":    {[]string{"machines/liquid-tray"}, 2, which},
		"no such hall":    {[]string{"halls/x"}, 4, "halls/x.yaml is missing\n"},
		"no such tree":    {[]string{"platforms/x"}, 4, "platforms/x is missing\n"},
		"no layout":       {[]string{"platforms/stage"}, 4, "platforms/stage has no layout.yaml\n"},
		"a name of a way": {[]string{"racks/../halls/pod"}, 2, which},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Main(append([]string{"roost", "layout", "--roost", testRoost}, c.args...), &stdout, &stderr)
			if want := "tyto roost layout: " + c.want; code != c.code || stdout.Len() > 0 || stderr.String() != want {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, stdout.String(), stderr.String(), c.code, want)
			}
		})
	}
	if text := layoutOf(t, "halls/pod"); !strings.Contains(text, "row-3/8") {
		t.Errorf("the hall is told as %q", text)
	}
}

// A hall with pods is told with them, to a person and to a program.
func TestLayoutPods(t *testing.T) {
	dir := t.TempDir()
	testkit.Must(t, os.CopyFS(dir, os.DirFS(testRoost)))
	f, err := os.OpenFile(filepath.Join(dir, "halls/mixed.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	testkit.Must(t, err)
	_, err = f.WriteString("pods:\n  p1: {rows: [\"row-{1,2}\"], aisle: cold-1}\n")
	testkit.Must(t, err)
	testkit.Must(t, f.Close())
	const table = "\npod  aisle   rows          racks\np1   cold-1  row-1, row-2  12\n\nstand "
	if text := layoutOf(t, "--roost", dir, "halls/mixed"); !strings.Contains(text, table) {
		t.Errorf("the hall is told as %q", text)
	}
	var h layoutfile.Hall
	testkit.Must(t, json.Unmarshal([]byte(layoutOf(t, "--roost", dir, "--json", "halls/mixed")), &h))
	if len(h.Pods) != 1 || h.Pods[0].Name != "p1" || h.Pods[0].Aisle.Name != "cold-1" || len(h.Pods[0].Stands) != 12 {
		t.Errorf("a program is told of the pods %+v", h.Pods)
	}
}
