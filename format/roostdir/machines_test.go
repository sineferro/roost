// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// machine is the head of a machine of one controller, c, and one error form, e.
const machine = "apiVersion: roost/v1\nkind: Machine\nfamily: plain\nstyles: {c: {}}\nerrors: {e: {}}\n"

// root is a machine of its service root alone.
const root = machine + "resources:\n  - {path: /redfish/v1, style: c, body: {Id: r}}\n"

// read is the names of a roost's machines, read one at a time, or the error reading them.
func read(t *testing.T, dir string) ([]string, error) {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var names []string
	return names, r.EachMachine(func(name string, _ *machinefile.Machine) error {
		names = append(names, name)
		return nil
	})
}

func TestMachineByName(t *testing.T) {
	open := func(t *testing.T, files map[string]string) *roostdir.Roost {
		t.Helper()
		r, err := roostdir.Open(made(t, files))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	t.Run("a machine of the roost is read by its name, as it is read among the rest", func(t *testing.T) {
		r := open(t, map[string]string{"machines/m1.yaml": root, "machines/m2.yaml": root + "# two\n"})
		m, err := r.Machine("m2")
		if err != nil || m.Family != "plain" {
			t.Fatalf("Machine(m2) = %v, %v", m, err)
		}
	})
	t.Run("a machine the roost lacks, or a name outside the layout, is refused as missing, quoting nothing", func(t *testing.T) {
		r := open(t, map[string]string{"machines/m1.yaml": root})
		for _, name := range []string{"m9", "../m1", ""} {
			_, err := r.Machine(name)
			if !errors.Is(err, yamlfile.ErrMissing) || strings.Contains(fmt.Sprint(err), "..") {
				t.Errorf("Machine(%q) = %v, want it missing", name, err)
			}
		}
	})
	t.Run("a machine that does not read is refused by its file", func(t *testing.T) {
		r := open(t, map[string]string{"machines/m1.yaml": root + "colour: HUNTER2\n"})
		if _, err := r.Machine("m1"); !testkit.Says(fmt.Sprint(err), "roost: machines/m1.yaml has an unknown field") {
			t.Errorf("Machine(m1) = %v", err)
		}
	})
}

func TestEachMachine(t *testing.T) {
	t.Run("a roost's machines read one at a time by name, its dotfiles not read; with no directory, none", func(t *testing.T) {
		got, err := read(t, made(t, map[string]string{"machines/m2.yaml": root, "machines/m1.yaml": root,
			"machines/.HUNTER2.yaml": "x"}))
		if err != nil || !slices.Equal(got, []string{"m1", "m2"}) {
			t.Errorf("read %v, %v; want m1 then m2", got, err)
		}
		if got, err := read(t, made(t, nil)); err != nil || len(got) != 0 {
			t.Errorf("no machines directory: %v, %v; want none", got, err)
		}
	})
	t.Run("a machine refused is refused by its file's name, quoting nothing", func(t *testing.T) {
		_, err := read(t, made(t, map[string]string{"machines/m1.yaml": root + "colour: HUNTER2\n"}))
		if want := "roost: machines/m1.yaml has an unknown field"; !testkit.Says(fmt.Sprint(err), want) {
			t.Errorf("read = %v, want %q", err, want)
		}
	})
	t.Run("a file not of the layout is refused", func(t *testing.T) {
		_, err := read(t, made(t, map[string]string{"machines/HUNTER2.yml": root}))
		if want := "roost: machines is not laid out as a roost: " + stray; !testkit.Says(fmt.Sprint(err),
			want) {
			t.Errorf("read = %v, want %q", err, want)
		}
	})
	t.Run("1024 machines read; 1025 are refused", func(t *testing.T) {
		files := map[string]string{}
		for i := range 1025 {
			files[fmt.Sprintf("machines/m%04d.yaml", i)] = root
		}
		if _, err := read(t, made(t, files)); !testkit.Says(fmt.Sprint(err),
			"roost: machines holds more entries than allowed: at most 1024") {
			t.Errorf("1025 machines: %v", err)
		}
		delete(files, "machines/m1024.yaml")
		files["machines/.DS_Store"] = ""
		if got, err := read(t, made(t, files)); err != nil || len(got) != 1024 {
			t.Errorf("1024 machines: %d, %v", len(got), err)
		}
	})
	// The bounds are lowered to a sixty-fourth of their own, in the same proportions, so that the roost a case writes
	// stays small; TestMachineDefaults pins the bounds themselves.
	t.Run("machines of eight files' bytes in all read; a byte more is refused", func(t *testing.T) {
		defer roostdir.SetMachineLimits(roostdir.MachineLimits{File: 512 << 10, Total: 4 << 20, Nodes: 256 << 10})()
		files := map[string]string{}
		for i := range 7 {
			files[fmt.Sprintf("machines/m%02d.yaml", i)] = testkit.Pad(root, 512<<10)
		}
		files["machines/y.yaml"] = testkit.Pad(root, 512<<10-len(root))
		files["machines/z.yaml"] = root
		if _, err := read(t, made(t, files)); err != nil {
			t.Errorf("4 MiB: %v", err)
		}
		files["machines/y.yaml"] = testkit.Pad(root, 512<<10-len(root)+1)
		if _, err := read(t, made(t, files)); !testkit.Says(fmt.Sprint(err),
			"roost: machines/z.yaml takes the files over their byte limit") {
			t.Errorf("a byte more: %v", err)
		}
	})
	t.Run("machines of eight files' nodes in all read; a node more is refused", func(t *testing.T) {
		defer roostdir.SetMachineLimits(roostdir.MachineLimits{File: 512 << 10, Total: 4 << 20, Nodes: 256 << 10})()
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(root), &doc); err != nil {
			t.Fatal(err)
		}
		small := testkit.Nodes(&doc)
		files := map[string]string{}
		for i := range 7 {
			files[fmt.Sprintf("machines/m%02d.yaml", i)] = testkit.MachineOfNodes(t, 32<<10)
		}
		files["machines/y.yaml"] = testkit.MachineOfNodes(t, 32<<10-small)
		files["machines/z.yaml"] = root
		if _, err := read(t, made(t, files)); err != nil {
			t.Errorf("256 Ki nodes: %v", err)
		}
		files["machines/y.yaml"] = testkit.MachineOfNodes(t, 32<<10-small+1)
		if _, err := read(t, made(t, files)); !testkit.Says(fmt.Sprint(err),
			"roost: machines/z.yaml takes the nodes over their limit") {
			t.Errorf("a node more: %v", err)
		}
	})
	t.Run("a link where the machines belong, or to a machine outside, is refused, not followed", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "elsewhere")
		write(t, filepath.Join(out, "m1.yaml"), root)
		dir := made(t, nil)
		if err := os.Symlink(out, filepath.Join(dir, "machines")); err != nil {
			t.Fatal(err)
		}
		if _, err := read(t, dir); !testkit.Says(fmt.Sprint(err), "roost: machines is not laid out as a roost: not a directory") {
			t.Errorf("a linked directory: %v", err)
		}
		other := made(t, map[string]string{"machines/.keep": ""})
		if err := os.Symlink(filepath.Join(out, "m1.yaml"), filepath.Join(other, "machines", "m1.yaml")); err != nil {
			t.Fatal(err)
		}
		if err := checks(other); !testkit.Says(fmt.Sprint(err), "roost: machines/m1.yaml cannot be read") {
			t.Errorf("a linked file: %v", err)
		}
	})
	t.Run("a FIFO where a machine belongs is refused, not waited on", func(t *testing.T) {
		dir := made(t, map[string]string{"machines/.keep": ""})
		if err := syscall.Mkfifo(filepath.Join(dir, "machines", "m1.yaml"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- checks(dir) }()
		select {
		case err := <-done:
			if want := "roost: machines/m1.yaml is not a regular file"; !testkit.Says(fmt.Sprint(err), want) {
				t.Errorf("Check = %v, want %q", err, want)
			}
		case <-time.After(failsafe):
			t.Fatal("Check waited on the FIFO")
		}
	})
	t.Run("what f refuses stops the read", func(t *testing.T) {
		r, err := roostdir.Open(made(t, map[string]string{"machines/m1.yaml": root, "machines/m2.yaml": root}))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		stop, seen := errors.New("stop"), 0
		err = r.EachMachine(func(string, *machinefile.Machine) error { seen++; return stop })
		if !errors.Is(err, stop) || seen != 1 {
			t.Errorf("EachMachine = %v after %d machines, want stop after one", err, seen)
		}
	})
}

func TestCheckMachines(t *testing.T) {
	withTree := platformAt("p1", nil)
	withTree["machines/m1.yaml"] = root + "platform: p1\n"
	withTree["families/plain.yaml"] = "apiVersion: roost/v1\nkind: Family\nbaseline: dmtf\n"
	if err := checks(made(t, withTree)); err != nil {
		t.Errorf("a machine whose family and platform tree the roost has: %v", err)
	}
	if err := checks(made(t, map[string]string{"machines/m1.yaml": strings.Replace(root, "plain", "dmtf", 1)})); err != nil {
		t.Errorf("a machine of the built-in baseline: %v", err)
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		said  string
	}{
		{"a family neither has", map[string]string{"machines/m1.yaml": root},
			"roost: machines/m1.yaml names a family the roost and this build do not have"},
		{"a platform tree the roost lacks", map[string]string{"machines/m1.yaml": strings.Replace(root, "plain", "dmtf", 1) +
			"platform: p1\n"}, "roost: machines/m1.yaml names a platform tree the roost does not have"},
		{"a machine refused", map[string]string{"machines/m1.yaml": "HUNTER2"},
			"roost: machines/m1.yaml has a value of the wrong type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checks(made(t, c.files)); !testkit.Says(fmt.Sprint(err), c.said) {
				t.Errorf("Check = %v, want %q", err, c.said)
			}
		})
	}
}

func TestCapabilities(t *testing.T) {
	files := platformAt("p1", map[string]string{"bundles/b2.yaml": tree["bundles/b1.yaml"],
		"controllers/ctl/L1.yaml": tree["controllers/ctl/L1.yaml"] +
			"capabilities:\n  reset: {}\n  boot-order: {}\n  virtual-media: {protocols: [HTTP]}\n"})
	r, err := roostdir.Open(made(t, files))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got, err := r.Capabilities("p1"); err != nil || !slices.Equal(got, []string{"boot-order", "reset", "virtual-media"}) {
		t.Errorf("Capabilities = %v, %v; want those the tree names, sorted, once each", got, err)
	}
	if got, err := r.Capabilities("none"); err == nil {
		t.Errorf("a tree the roost lacks: %v", got)
	}
}

// A machine read again is read as its file is now, and each reading is the caller's own.
func TestMachineReadAgain(t *testing.T) {
	t.Parallel()
	dir := made(t, map[string]string{"machines/m1.yaml": root + "# read first by " + t.Name() + "\n"})
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	first, err := r.Machine("m1")
	if err != nil {
		t.Fatal(err)
	}
	first.Resources[0].Path = "/redfish/v1/changed"
	if again, err := r.Machine("m1"); err != nil || again.Resources[0].Path != "/redfish/v1" {
		t.Errorf("a machine read again (%v) is not its file's after another reading of it was changed", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machines", "m1.yaml"), []byte(machine+"resources: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Machine("m1"); err == nil {
		t.Error("a machine whose file broke since it was read is read as it was")
	}
}

// Machines read before are charged to a directory's node budget as their first reading was, node for node.
func TestMachinesReadAgainChargeTheBudget(t *testing.T) {
	const n = 300
	one := testkit.MachineOfNodes(t, n) + "# read first by " + t.Name() + "\n"
	r, err := roostdir.Open(made(t, map[string]string{"machines/m1.yaml": one, "machines/m2.yaml": one}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	each := func() error { return r.EachMachine(func(string, *machinefile.Machine) error { return nil }) }
	restore := roostdir.SetMachineLimits(roostdir.MachineLimits{Nodes: 2 * n})
	defer restore()
	for _, read := range []string{"first", "again"} {
		if err := each(); err != nil {
			t.Fatalf("machines of %d nodes, read %s within a budget of as many = %v", 2*n, read, err)
		}
	}
	roostdir.SetMachineLimits(roostdir.MachineLimits{Nodes: 2*n - 1})
	if err := each(); !errors.Is(err, yamlfile.ErrNodes) {
		t.Errorf("machines of %d nodes, read again within a budget of one fewer = %v, want %v", 2*n, err, yamlfile.ErrNodes)
	}
}

// The bounds a roost's machines are read within, as the roost reference states them.
func TestMachineDefaults(t *testing.T) {
	want := roostdir.MachineLimits{File: 32 << 20, Total: 256 << 20, Nodes: 16 << 20}
	if got := roostdir.DefaultMachineLimits(); got != want {
		t.Errorf("machine bounds = %+v, want %+v", got, want)
	}
}
