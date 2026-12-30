// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"fmt"
	"github.com/sineferro/roost/testing/testkit"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
)

// scIPMI is a scenario that needs IPMI whose steps are a read that saves tag and the ipmi steps given, each the members
// within its braces.
func scIPMI(steps ...string) string {
	out := scHead + "needs: [ipmi]\nroles: [m]\nwith: {h: \"41\", long: 1, l: [a], yes: true, none: null, odd: \"4\"}\nsteps:\n" +
		"  - {request: {login: admin, method: GET, path: /redfish/v1, save: [{name: tag, at: /Id}]}}\n"
	for _, s := range steps {
		out += "  - ipmi: {" + s + "}\n"
	}
	return out
}

// A tree whose set serves IPMI meets the need, and one whose set does not leaves the scenario unrun: only the tree that
// runs it has its bundle judged.
func TestCheckScenariosNeedingIPMI(t *testing.T) {
	body := strings.Replace(scIPMI("login: admin, "+"netFn: 0x06, command: 0x01"), "roles: [m]", "start: {bundle: HUNTER2}", 1)
	for _, serves := range []bool{true, false} {
		dir := scRoost(t, map[string]string{"s1.yaml": body})
		if serves {
			file := filepath.Join(dir, "platforms", "p1", filepath.FromSlash(setAt))
			set, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, append(set, "ipmi: {}\n"...), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := checks(dir); errors.Is(err, roostdir.ErrNoBundle) != serves || !serves && err != nil {
			t.Errorf("with IPMI %v, Check = %v, want the scenario run, and its bundle refused, only with it", serves, err)
		}
	}
}

func TestCheckScenarios(t *testing.T) {
	run := func(extra string) string {
		return scHead + extra + "steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"
	}
	for _, c := range []struct{ name, body string }{
		{"a scenario with nothing to check against", run("")},
		{"a role a family has", run("roles: [manager]\n")},
		{"a machine the roost has", run("machines: {m1: {start: {bundle: b2}}}\n")},
		{"a start bundle the tree has",
			run("start: {bundle: b2}\nneeds: [reset, relay]\n")},
		{"a bundle step the tree has", scHead + "needs: [relay]\nsteps:\n  - bundle: {bundle: b2}\n"},
		{"a bundle step named by a parameter",
			scHead + "needs: [relay]\nwith: {b: b2}\nsteps:\n  - bundle: {bundle: \"{b}\"}\n"},
		{"a bundle no machine that would run it lacks, for a need no machine but one has",
			scHead + "needs: [relay]\nstart: {bundle: b2}\nsteps:\n  - bundle: {bundle: b1}\n"},
		{"a bundle a machine that would not run it lacks, for a role its family lacks",
			scHead + "roles: [manager]\nstart: {bundle: HUNTER2}\nsteps:\n  - bundle: {bundle: b1}\n" +
				"machines: {m1: {start: {bundle: b2}}}\n"},
		{"a scenario of a need no machine has", run("needs: [post-code]\nstart: {bundle: HUNTER2}\n")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checks(scRoost(t, map[string]string{"s1.yaml": c.body})); err != nil {
				t.Errorf("Check = %v", err)
			}
		})
	}
	for _, c := range []struct {
		name, body, said string
	}{
		{"a role no family has", run("roles: [manager, HUNTER2]\n"),
			"roost: scenarios/s1.yaml names a role no family has: /roles/1"},
		{"a machine the roost lacks", run("machines: {HUNTER2: {}}\n"),
			"roost: scenarios/s1.yaml names a machine the roost does not have: /machines/HUNTER2"},
		{"a start bundle the tree lacks", run("needs: [relay]\nstart: {bundle: b3}\n"),
			"roost: scenarios/s1.yaml names a bundle a machine that would run it lacks: /start/bundle, for machine m1"},
		{"a start bundle for a machine with no tree", run("start: {bundle: b1}\n"),
			"roost: scenarios/s1.yaml names a bundle a machine that would run it lacks: /start/bundle, for machine m2"},
		{"a bundle step the tree lacks", scHead + "needs: [relay]\nsteps:\n  - bundle: {bundle: b2}\n  - bundle: {bundle: b3}\n",
			"roost: scenarios/s1.yaml names a bundle a machine that would run it lacks: /steps/1/bundle, for machine m1"},
		{"a machine's own start the tree lacks", run("needs: [relay]\nmachines: {m1: {start: {bundle: b3}}}\n"),
			"roost: scenarios/s1.yaml names a bundle a machine that would run it lacks: /machines/m1/start/bundle, " +
				"for machine m1"},
		{"a scenario refused", run("") + "HUNTER2: x\n", "roost: scenarios/s1.yaml has an unknown field"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checks(scRoost(t, map[string]string{"s1.yaml": c.body})); !testkit.Says(fmt.Sprint(err), c.said) {
				t.Errorf("Check = %v, want %q", err, c.said)
			}
		})
	}
}

// TestCheckScenariosNeedingDivergences pins that a platform tree whose register lists a divergence meets the need
// divergences without the machine declaring it, so the check holds the scenarios that need it to the machine's tree.
func TestCheckScenariosNeedingDivergences(t *testing.T) {
	const register = "apiVersion: roost/v1\nkind: Divergences\nentries:\n" +
		"  dv-1: {path: /redfish/v1/Systems/1, what: a stated difference, from: provisional}\n"
	roostOf := func(t *testing.T, listed bool, body string) string {
		t.Helper()
		dir := scRoost(t, map[string]string{"s1.yaml": body})
		if listed {
			file := filepath.Join(dir, "platforms", "p1", "divergences.yaml")
			if err := os.WriteFile(file, []byte(register), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	const missing = scHead + "needs: [divergences]\nstart: {bundle: HUNTER2}\n" +
		"steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"
	const named = scHead + "needs: [divergences]\nstart: {bundle: b2}\n" +
		"steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"
	t.Run("a scenario a divergent tree runs is held to the tree's bundles", func(t *testing.T) {
		if err := checks(roostOf(t, true, missing)); !errors.Is(err, roostdir.ErrNoBundle) {
			t.Errorf("Check = %v, want the bundle the divergent tree lacks refused", err)
		}
	})
	t.Run("and is checked in the bundle it names", func(t *testing.T) {
		ch, err := checked(t, roostOf(t, true, named))
		if err != nil {
			t.Fatal(err)
		}
		if got := variantsOf(t, ch, "m1"); !slices.Equal(got, []string{"b1[]", "b2[]"}) {
			t.Errorf("m1 is checked in %v, want the tree's starts", got)
		}
	})
	t.Run("a tree with no register is not run by the scenario, whatever it names", func(t *testing.T) {
		if err := checks(roostOf(t, false, missing)); err != nil {
			t.Errorf("Check = %v, want the scenario no machine runs left alone", err)
		}
		ch, err := checked(t, roostOf(t, false, named))
		if err != nil {
			t.Fatal(err)
		}
		if got := variantsOf(t, ch, "m1"); !slices.Equal(got, []string{"b1[]", "b2[]"}) {
			t.Errorf("m1 is checked in %v, want the scenario it does not run left out", got)
		}
	})
}

// TestCheckScenariosNeedingFirmwareSteps pins that a platform tree with a firmware step graph meets the need
// firmware-steps, and one without does not, so a scenario that moves by the graph runs only where there is one.
func TestCheckScenariosNeedingFirmwareSteps(t *testing.T) {
	const missing = scHead + "needs: [firmware-steps]\nstart: {bundle: HUNTER2}\n" +
		"steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"
	for _, graph := range []bool{true, false} {
		dir := scRoost(t, map[string]string{"s1.yaml": missing})
		if graph {
			file := filepath.Join(dir, "platforms", "p1", "firmware-steps.yaml")
			steps := "apiVersion: roost/v1\nkind: FirmwareSteps\nnext: {b1: [b2], b2: []}\n"
			if err := os.WriteFile(file, []byte(steps), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := checks(dir); errors.Is(err, roostdir.ErrNoBundle) != graph || !graph && err != nil {
			t.Errorf("with a graph %v, Check = %v, want the scenario run, and its bundle refused, only with one", graph, err)
		}
	}
}

func TestCheckScenarioLevel(t *testing.T) {
	t.Run("T-MODEL-445", func(t *testing.T) {
		const said = "roost: scenarios/s1.yaml names a level act a machine that would run it cannot take: machine m2"
		step := "steps:\n  - operator: {act: level, body: {bundle: b2}}\n"
		entry := "schedule:\n  - {after: 1m, act: level, body: {bundle: b2}}\n"
		added := "steps:\n  - operator: {act: schedule-add, body: {after: 1m, act: level, body: {bundle: b2}}}\n"
		// m2 has no platform tree: a scenario with no needs runs on it, one that needs relay does not.
		for name, body := range map[string]string{"a step": step, "an entry": entry, "a step's schedule-add": added} {
			t.Run(name+" on a machine with no tree is refused", func(t *testing.T) {
				if err := checks(scRoost(t, map[string]string{"s1.yaml": scHead + body})); !testkit.Says(fmt.Sprint(err), said) {
					t.Errorf("Check = %v, want %q", err, said)
				}
			})
			t.Run(name+" where every machine that runs it has a tree is taken", func(t *testing.T) {
				if err := checks(scRoost(t, map[string]string{"s1.yaml": scHead + "needs: [relay]\n" + body})); err != nil {
					t.Errorf("Check = %v, want it taken", err)
				}
			})
		}
		t.Run("another act on a machine with no tree is taken", func(t *testing.T) {
			body := scHead + "schedule:\n  - {after: 1m, act: clock-scale, body: {scale: 2}}\n" +
				"steps:\n  - operator: {act: schedule-add, body: {after: 1m, act: clock-scale, body: {scale: 2}}}\n"
			if err := checks(scRoost(t, map[string]string{"s1.yaml": body})); err != nil {
				t.Errorf("Check = %v, want it taken", err)
			}
		})
	})
}

// A scenario refused for a step says which, after its file.
func TestCheckScenarioStep(t *testing.T) {
	err := checks(scRoost(t, map[string]string{"s1.yaml": scIPMI("login: admin, netFn: 7, command: 1")}))
	want := "roost: scenarios/s1.yaml " + bad + "/steps/1/ipmi/netFn: a netFn that no request has: it is even, and 0x00 to 0x3e"
	if !testkit.Says(fmt.Sprint(err), want) {
		t.Errorf("Check = %v, want %q", err, want)
	}
}
