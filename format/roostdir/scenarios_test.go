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
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// scHead is the head of a scenario, and scSteps, scReqs and scWait a scenario of steps, of one session's requests, and
// of one wait's request, each a block of the lines the scenario holds under its key.
const scHead = "apiVersion: roost/v1\nkind: Scenario\n"

func scSteps(steps string) string { return scHead + "steps:\n" + steps }

func scReqs(reqs string) string {
	return scSteps("  - session:\n      login: admin\n      requests:\n" + reqs)
}

func scReq(r string) string { return scReqs("        - " + r + "\n") }

// scClient is a step of the client redfishtool, given the rest of its members in braces.
func scClient(c string) string { return scNamed("redfishtool", c) }

// scNamed is a client step of the name given, and the rest of its members in braces.
func scNamed(name, c string) string {
	return scSteps("  - client: {name: " + name + ", " + strings.TrimPrefix(c, "{") + "\n")
}

const scRead = "{method: GET, path: /redfish/v1}"

const bad = "is not a valid scenario: "

// scFiles is a roost of the scenario files by name.
func scFiles(files map[string]string) map[string]string {
	out := map[string]string{}
	for name, body := range files {
		out["scenarios/"+name] = body
	}
	return out
}

// scNames is the names of a roost's scenarios, read one at a time, or the error reading them.
func scNames(t *testing.T, dir string) ([]string, error) {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var names []string
	return names, r.EachScenario(func(name string, _ *scenariofile.Scenario) error {
		names = append(names, name)
		return nil
	})
}

// read2 reads a roost's machines and then its scenarios, each to the end.
func read2(t *testing.T, dir string) (int, error) {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	n := 0
	count := func() { n++ }
	if err := r.EachMachine(func(string, *machinefile.Machine) error { count(); return nil }); err != nil {
		return n, err
	}
	return n, r.EachScenario(func(string, *scenariofile.Scenario) error { count(); return nil })
}

// scRoost is a roost of a machine of a family with a role, on a tree of two bundles that names a capability, and the
// scenario files given.
func scRoost(t *testing.T, files map[string]string) string {
	t.Helper()
	all := platformAt("p1", map[string]string{"bundles/b2.yaml": tree["bundles/b1.yaml"],
		"controllers/ctl/L1.yaml": tree["controllers/ctl/L1.yaml"] + "capabilities:\n  reset: {}\n"})
	all["families/roled.yaml"] = "apiVersion: roost/v1\nkind: Family\nbaseline: dmtf\n" +
		"roles: {manager: /redfish/v1/Managers/1}\ndefaults: {relays: {sat: {skew: {value: 3s, from: manual}}}}\n"
	all["families/plain.yaml"] = "apiVersion: roost/v1\nkind: Family\nbaseline: dmtf\n"
	all["machines/m1.yaml"] = strings.Replace(root, "family: plain", "family: roled", 1) +
		"platform: p1\nswitches: [s1]\n"
	all["machines/m2.yaml"] = root
	for name, body := range files {
		all["scenarios/"+name] = body
	}
	return made(t, all)
}

// startRoost is a roost of the machine m1 on the tree p1, whose capture turns on m1's switch s1 and which can reset, with
// the bundles b1 and b2 when two is set, and the machine bare, which has no tree.
func startRoost(t testing.TB, two bool) *roostdir.Roost {
	t.Helper()
	const set = "controllers/ctl/L1.yaml"
	edits := map[string]string{set: strings.Replace(tree[set], "captures: [{machine: m1}]",
		"captures: [{machine: m1, on: [s1]}]", 1) + "capabilities:\n  reset: {}\n"}
	if two {
		edits["bundles/b2.yaml"] = tree["bundles/b1.yaml"]
	}
	files := platformAt("p1", edits)
	files["machines/m1.yaml"] += "switches: [s1]\n"
	files["machines/bare.yaml"] = root
	files["scenarios/s.yaml"] = scWith("start: {bundle: b2}\n")
	r, err := roostdir.Open(made(t, files))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// scWith is a scenario of one request, with the head's lines before its steps.
func scWith(head string) string {
	return scHead + head + strings.TrimPrefix(scReq(scRead), scHead)
}

func startScenario(t *testing.T, head string) *scenariofile.Scenario {
	t.Helper()
	s, err := scenariofile.Read([]byte(scWith(head)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStartOf(t *testing.T) {
	t.Run("T-MODEL-336", func(t *testing.T) {
		for _, c := range []struct {
			name, head, machine, tree string
			two                       bool
			want                      roostdir.Launch
			ok                        bool
		}{
			{"the machine's own start wins over the scenario's", "start: {bundle: b2}\nmachines:\n  m1: {start: {bundle: b1}}\n",
				"m1", "p1", true, roostdir.Launch{Tree: "p1", Bundle: "b1", Machine: "m1", On: []string{"s1"}}, true},
			{"the scenario's start serves a machine it has no entry for",
				"start: {bundle: b2}\nmachines:\n  other: {start: {bundle: b1}}\n",
				"m1", "p1", true, roostdir.Launch{Tree: "p1", Bundle: "b2", Machine: "m1", On: []string{"s1"}}, true},
			{"an entry with no start leaves the scenario's", "start: {bundle: b2}\nmachines:\n  m1: {with: {}}\n",
				"m1", "p1", true, roostdir.Launch{Tree: "p1", Bundle: "b2", Machine: "m1", On: []string{"s1"}}, true},
			{"the tree's only bundle, when nothing names one", "", "m1", "p1", false,
				roostdir.Launch{Tree: "p1", Bundle: "b1", Machine: "m1", On: []string{"s1"}}, true},
			{"a tree of several bundles and no start is none", "", "m1", "p1", true, roostdir.Launch{}, false},
			{"a machine with no tree starts on no bundle, whatever is named", "start: {bundle: b2}\n", "bare", "", true,
				roostdir.Launch{Machine: "bare"}, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				got, ok, err := startRoost(t, c.two).StartOf(startScenario(t, c.head), c.machine, c.tree)
				if err != nil || ok != c.ok || got.Tree != c.want.Tree || got.Bundle != c.want.Bundle ||
					got.Machine != c.want.Machine || !slices.Equal(got.On, c.want.On) {
					t.Errorf("StartOf = %+v, %v, %v; want %+v, %v", got, ok, err, c.want, c.ok)
				}
			})
		}
		t.Run("a start the tree lacks is an error, not a launch", func(t *testing.T) {
			_, ok, err := startRoost(t, false).StartOf(startScenario(t, "start: {bundle: b9}\n"), "m1", "p1")
			if err == nil || ok {
				t.Errorf("StartOf = %v, %v; want an error", ok, err)
			}
		})
		t.Run("a tree the roost lacks is an error", func(t *testing.T) {
			if _, ok, err := startRoost(t, false).StartOf(startScenario(t, ""), "m1", "none"); err == nil || ok {
				t.Errorf("StartOf = %v, %v; want an error", ok, err)
			}
		})
	})
}

func TestScenarioNamed(t *testing.T) {
	r := startRoost(t, true)
	t.Run("a scenario of the roost reads as EachScenario reads it", func(t *testing.T) {
		s, err := r.Scenario("s")
		if err != nil || s.Start == nil || s.Start.Bundle != "b2" {
			t.Errorf("Scenario(s) = %+v, %v; want its start b2", s, err)
		}
	})
	t.Run("a name the roost lacks, or no name, is missing", func(t *testing.T) {
		for _, name := range []string{"nope", "", "../machines/m1", "a/b", ".s", "./s", "S"} {
			if _, err := r.Scenario(name); !errors.Is(err, yamlfile.ErrMissing) {
				t.Errorf("Scenario(%q) = %v, want ErrMissing", name, err)
			}
		}
	})
	t.Run("a scenarios directory outside the layout is refused, not missing", func(t *testing.T) {
		files := platformAt("p1", nil)
		files["scenarios/s.yaml"], files["scenarios/notes.txt"] = scWith(""), "x"
		stray, err := roostdir.Open(made(t, files))
		if err != nil {
			t.Fatal(err)
		}
		defer stray.Close()
		if _, err := stray.Scenario("s"); !errors.Is(err, roostdir.ErrLayout) {
			t.Errorf("Scenario(s) = %v, want ErrLayout", err)
		}
	})
	t.Run("a roost with no scenarios has none to read", func(t *testing.T) {
		bare, err := roostdir.Open(made(t, platformAt("p1", nil)))
		if err != nil {
			t.Fatal(err)
		}
		defer bare.Close()
		if _, err := bare.Scenario("s"); !errors.Is(err, yamlfile.ErrMissing) {
			t.Errorf("Scenario(s) = %v, want ErrMissing", err)
		}
	})
}

func TestOffered(t *testing.T) {
	r := startRoost(t, false)
	table, err := profile.Families(r.Families())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"m1": true, "bare": false} {
		o, err := r.Machine(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Offered(o, table)
		if err != nil || slices.Contains(got, "reset") != want {
			t.Errorf("%s offers %v, %v; want reset %v, as its tree has it", name, got, err, want)
		}
	}
}

func FuzzScenarioName(f *testing.F) {
	for _, s := range []string{"s", "nope", "", "../machines/m1", "a/b", ".s", "./s", "S", "s.yaml", "s\x00"} {
		f.Add(s)
	}
	r := startRoost(f, true)
	f.Fuzz(func(t *testing.T, name string) {
		s, err := r.Scenario(name)
		if (err == nil) != (name == "s") || err == nil && s.Start == nil {
			t.Errorf("Scenario(%q) = %v, %v; only s reads", name, s, err)
		}
	})
}

func TestEachScenario(t *testing.T) {
	read := scReq(scRead)
	t.Run("a roost's scenarios read one at a time by name, its dotfiles not read; with no directory, none", func(t *testing.T) {
		got, err := scNames(t, made(t, scFiles(map[string]string{"s2.yaml": read, "s1.yaml": read, ".HUNTER2.yaml": "x"})))
		if err != nil || !slices.Equal(got, []string{"s1", "s2"}) {
			t.Errorf("read %v, %v; want s1 then s2", got, err)
		}
		if got, err := scNames(t, made(t, nil)); err != nil || len(got) != 0 {
			t.Errorf("no scenarios directory: %v, %v; want none", got, err)
		}
	})
	t.Run("a scenario refused is refused by its file's name, quoting nothing", func(t *testing.T) {
		_, err := scNames(t, made(t, scFiles(map[string]string{"s1.yaml": read + "HUNTER2: x\n"})))
		if want := "roost: scenarios/s1.yaml has an unknown field"; !testkit.Says(fmt.Sprint(err), want) {
			t.Errorf("read = %v, want %q", err, want)
		}
		_, err = scNames(t, made(t, scFiles(map[string]string{"s1.yaml": scReq("{method: HUNTER2, path: /redfish/v1}")})))
		if want := "roost: scenarios/s1.yaml is not a valid scenario: /steps/0/session/requests/0/method: " +
			"a method that is none of GET, POST, PATCH, PUT and DELETE"; !testkit.Says(fmt.Sprint(err), want) {
			t.Errorf("read = %v, want %q", err, want)
		}
	})
	t.Run("a file not of the layout is refused", func(t *testing.T) {
		_, err := scNames(t, made(t, scFiles(map[string]string{"HUNTER2.yml": read})))
		if want := "roost: scenarios is not laid out as a roost: " + stray; !testkit.Says(fmt.Sprint(err),
			want) {
			t.Errorf("read = %v, want %q", err, want)
		}
	})
	t.Run("1024 scenarios read; 1025 are refused", func(t *testing.T) {
		files := map[string]string{}
		for i := range 1025 {
			files[fmt.Sprintf("s%04d.yaml", i)] = read
		}
		if _, err := scNames(t, made(t, scFiles(files))); !testkit.Says(fmt.Sprint(err),
			"roost: scenarios holds more entries than allowed: at most 1024") {
			t.Errorf("1025 scenarios: %v", err)
		}
		delete(files, "s1024.yaml")
		if got, err := scNames(t, made(t, scFiles(files))); err != nil || len(got) != 1024 {
			t.Errorf("1024 scenarios: %d, %v", len(got), err)
		}
	})
	t.Run("scenarios of the bytes of them all read; a byte more is refused", func(t *testing.T) {
		was, restore := roostdir.SetScenarioTotal(1 << 20)
		defer restore()
		if was != 16<<20 {
			t.Errorf("the scenarios of a roost take %d bytes in all, want 16 MiB", was)
		}
		files := map[string]string{"s1.yaml": testkit.Pad(read, 384<<10), "s2.yaml": testkit.Pad(read, 384<<10)}
		files["z.yaml"] = testkit.Pad(read, 1<<20-2*384<<10)
		if _, err := scNames(t, made(t, scFiles(files))); err != nil {
			t.Errorf("1 MiB: %v", err)
		}
		files["z.yaml"] = testkit.Pad(read, 1<<20-2*384<<10+1)
		if _, err := scNames(t, made(t,
			scFiles(files))); !testkit.Says(fmt.Sprint(err), "roost: scenarios/z.yaml takes the files over their byte limit") {
			t.Errorf("a byte more: %v", err)
		}
	})
	// The machines' test holds the budget at its value; these hold the scenarios to it, lowered.
	t.Run("scenarios of the roost's budget of nodes in all read; a node more is refused", func(t *testing.T) {
		defer roostdir.SetRoostNodes(16 << 10)()
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(read), &doc); err != nil {
			t.Fatal(err)
		}
		small := testkit.Nodes(&doc)
		files := map[string]string{}
		for i := range 3 {
			files[fmt.Sprintf("s%02d.yaml", i)] = testkit.ScenarioOfNodes(t, 4<<10)
		}
		files["y.yaml"] = testkit.ScenarioOfNodes(t, 4<<10-small)
		files["z.yaml"] = read
		if _, err := scNames(t, made(t, scFiles(files))); err != nil {
			t.Errorf("16 Ki nodes: %v", err)
		}
		files["y.yaml"] = testkit.ScenarioOfNodes(t, 4<<10-small+1)
		if _, err := scNames(t, made(t,
			scFiles(files))); !testkit.Says(fmt.Sprint(err), "roost: scenarios/z.yaml takes the nodes over their limit") {
			t.Errorf("a node more: %v", err)
		}
	})
	t.Run("the machines' nodes and the scenarios' are each their own budget", func(t *testing.T) {
		defer roostdir.SetRoostNodes(16 << 10)()
		files := map[string]string{}
		for i := range 4 {
			files[fmt.Sprintf("machines/m%02d.yaml", i)] = testkit.MachineOfNodes(t, 4<<10)
			files[fmt.Sprintf("scenarios/s%02d.yaml", i)] = testkit.ScenarioOfNodes(t, 4<<10)
		}
		dir := made(t, files)
		if _, err := read2(t, dir); err != nil {
			t.Errorf("both at 16 Ki nodes: %v", err)
		}
	})
	t.Run("a link where the scenarios belong, or to a scenario outside, is refused, not followed", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "elsewhere")
		write(t, filepath.Join(out, "s1.yaml"), read)
		dir := made(t, nil)
		if err := os.Symlink(out, filepath.Join(dir, "scenarios")); err != nil {
			t.Fatal(err)
		}
		if _, err := scNames(t, dir); !testkit.Says(fmt.Sprint(err),
			"roost: scenarios is not laid out as a roost: not a directory") {
			t.Errorf("a linked directory: %v", err)
		}
		other := made(t, map[string]string{"scenarios/.keep": ""})
		if err := os.Symlink(filepath.Join(out, "s1.yaml"), filepath.Join(other, "scenarios", "s1.yaml")); err != nil {
			t.Fatal(err)
		}
		if _, err := scNames(t, other); !testkit.Says(fmt.Sprint(err), "roost: scenarios/s1.yaml cannot be read") {
			t.Errorf("a linked file: %v", err)
		}
	})
	t.Run("a FIFO where a scenario belongs is refused, not waited on", func(t *testing.T) {
		dir := made(t, map[string]string{"scenarios/.keep": ""})
		if err := syscall.Mkfifo(filepath.Join(dir, "scenarios", "s1.yaml"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := scNames(t, dir); done <- err }()
		select {
		case err := <-done:
			if want := "roost: scenarios/s1.yaml is not a regular file"; !testkit.Says(fmt.Sprint(err), want) {
				t.Errorf("read = %v, want %q", err, want)
			}
		case <-time.After(failsafe):
			t.Fatal("the read waited on the FIFO")
		}
	})
	t.Run("what f refuses stops the read", func(t *testing.T) {
		r, err := roostdir.Open(made(t, scFiles(map[string]string{"s1.yaml": read, "s2.yaml": read})))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		stop, seen := errors.New("stop"), 0
		if err := r.EachScenario(func(string, *scenariofile.Scenario) error { seen++; return stop }); !errors.Is(err, stop) ||
			seen != 1 {
			t.Errorf("EachScenario = %v after %d scenarios, want stop after one", err, seen)
		}
	})
}
