// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

// What only a simulator can judge is given to it once, with its file and place: each recipe, however many bundles its tree
// has, and each command over IPMI, whichever machines run its scenario.
func TestCheckedEach(t *testing.T) {
	const recipe = "    storage: [{as: flash, size: 1MiB}]\n    network: [{port: eth0, serves: true}]\n"
	files := platformAt("p1", map[string]string{"bundles/b2.yaml": tree["bundles/b1.yaml"],
		"emulation/ctl.yaml": "apiVersion: roost/v1\nkind: Emulation\nrecipes:\n  - machine: {type: one}\n" + recipe})
	files["scenarios/none.yaml"] = scWith("")
	files["scenarios/sent.yaml"] = scHead + "needs: [ipmi]\nsteps:\n  - ipmi: {login: admin, suite: 4, netFn: 6, command: 1}\n" +
		"  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n" +
		"  - wait: {polls: 1, ipmi: {login: admin, suite: 3, netFn: 6, command: 1}, expect: {code: 0}}\n"
	ch, err := checked(t, made(t, files))
	testkit.Must(t, err)
	stop := errors.New("stop")
	var got []string
	recipes := func(end error) error {
		got = nil
		return ch.EachRecipe(func(file, controller, at string, r *platform.Recipe) error {
			got = append(got, file+" "+controller+" "+at+" "+r.Machine.Type)
			return end
		})
	}
	if err := recipes(nil); err != nil || !slices.Equal(got, []string{"platforms/p1/emulation/ctl.yaml ctl /recipes/0 one"}) {
		t.Errorf("the recipes are %q, %v", got, err)
	}
	if err := recipes(stop); !errors.Is(err, stop) {
		t.Errorf("EachRecipe = %v, want what its function gave", err)
	}
	commands := func(end error) error {
		got = nil
		return ch.EachIPMI(func(file, at string, s *scenariofile.IPMI) error {
			suite, _ := s.Cipher()
			got = append(got, file+" "+at+" "+string('0'+rune(suite.ID)))
			return end
		})
	}
	want := []string{"scenarios/sent.yaml /steps/0/ipmi 4", "scenarios/sent.yaml /steps/2/wait/ipmi 3"}
	if err := commands(nil); err != nil || !slices.Equal(got, want) {
		t.Errorf("the commands are %q, %v; want %q", got, err, want)
	}
	if err := commands(stop); !errors.Is(err, stop) || len(got) != 1 {
		t.Errorf("EachIPMI = %v after %q, want it to stop at the first", err, got)
	}
}
