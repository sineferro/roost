// SPDX-License-Identifier: BSD-3-Clause

package scenariofile_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/scenariofile"
)

// scEntry is one entry of a schedule as a scenario writes it.
func scEntry(after, act, body string) string {
	return "  - {after: " + after + ", act: " + act + ", body: " + body + "}\n"
}

// scSchedule is a scenario of the entries alone.
func scSchedule(head, entries string) string { return scHead + head + "schedule:\n" + entries }

const sched1 = "{feed: feed-a}"

func scMany(n int) string { return strings.Repeat(scEntry("1m", "machine-ac-loss", sched1), n) }

// The refusals of a schedule, and what it reads, each row of a scenario that reads but for the one thing it names.
var scScheduleRefusals = []scRow{
	{"an empty schedule", scHead + "schedule: []\nsteps:\n  - bundle: {bundle: b}\n",
		bad + "/schedule: a schedule of no entries"},
	{"257 entries", scSchedule("", scMany(257)), bad + "/schedule: a schedule of more than 256 entries"},
	{"no wait", scSchedule("", "  - {act: machine-ac-loss, body: "+sched1+"}\n"),
		bad + "/schedule/0: a scheduled act with no wait"},
	{"a negative wait", scSchedule("", scEntry("-1s", "machine-ac-loss", sched1)), bad + "/schedule/0/after: a wait below none"},
	{"a wait that is a number", scSchedule("", scEntry("60", "machine-ac-loss", sched1)), "has a value of the wrong type"},
	{"an act that is no operation id", scSchedule("", scEntry("1m", "\"Machine Loss\"", sched1)),
		bad + "/schedule/0/act: an act that is not an operation id"},
	{"no act", scSchedule("", "  - {after: 1m, body: "+sched1+"}\n"),
		bad + "/schedule/0/act: an act that is not an operation id"},
	{"no body", scSchedule("", "  - {after: 1m, act: machine-ac-loss}\n"), bad + "/schedule/0: an act of no body"},
	{"a body that is no object", scSchedule("", scEntry("1m", "machine-ac-loss", "[1]")),
		bad + "/schedule/0/body: an act's body that is not an object"},
	{"a saved value in a body", scSchedule("", scEntry("1m", "machine-ac-loss", "{feed: \"{$s}\"}")),
		bad + "/schedule/0/body: a placeholder of a name saved by no earlier step"},
	{"an item in a body", scSchedule("", scEntry("1m", "machine-ac-loss", "{feed: \"{item}\"}")),
		bad + "/schedule/0/body: an item outside a request that repeats"},
	{"a role the scenario does not name", scSchedule("", scEntry("1m", "machine-ac-loss", "{feed: \"{manager}\"}")),
		bad + "/schedule/0/body: a placeholder that is no parameter and no role of the scenario"},
	{"a desync arm with no need of it", scSchedule("", scEntry("1m", "desync-arm", "{controller: bmc, effect: x}")),
		bad + "/schedule/0/act: an act that needs a capability the scenario does not need"},
	{"an update expectation that needs desync only", scSchedule("needs: [desync]\n",
		scEntry("1m", "update-expect-clear", "{all: true}")),
		bad + "/schedule/0/act: an act that needs a capability the scenario does not need"},
	{"a step's schedule-add of an act with no need of it", scSteps("  - operator: {act: schedule-add, body: " +
		"{after: 1m, act: desync-arm, body: {controller: bmc, effect: x}}}\n"),
		bad + "/steps/0/operator/body/act: an act that needs a capability the scenario does not need"},
	{"a step's schedule-add of an act named by a placeholder", scHead + "with: {a: desync-arm}\nsteps:\n  - operator: " +
		"{act: schedule-add, body: {after: 1m, act: \"{a}\", body: {controller: bmc, effect: x}}}\n",
		bad + "/steps/0/operator/body/act: a scheduled act that is named by a placeholder"},
	{"a key in an entry that is none", scSchedule("", "  - {after: 1m, act: machine-ac-loss, body: "+sched1+
		", expect: {status: 200}}\n"), "has an unknown field"},
	{"a schedule on a machine", scHead + "machines: {m: {schedule: []}}\nsteps:\n  - bundle: {bundle: b}\n",
		"has an unknown field"},
	{"an empty list of steps beside a schedule", scSchedule("steps: []\n", scEntry("1m", "machine-ac-loss", sched1)),
		bad + "/steps: no steps"},
	{"a value a step saves, in a body", scSchedule("", scEntry("1m", "machine-ac-loss", "{feed: \"{$s}\"}")) +
		"steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1, save: [{name: s, at: /Id}]}]}\n",
		bad + "/schedule/0/body: a placeholder of a name saved by no earlier step"},
}

var scScheduleAccepted = []scRow{
	{"entries alone, the first due at once", scSchedule("", scEntry("0s", "machine-ac-loss", sched1)+
		scEntry("720h", "machine-ac-restore", sched1)), ""},
	{"256 entries", scSchedule("", scMany(256)), ""},
	{"entries and steps", scSteps("  - bundle: {bundle: b}\n") + "schedule:\n" +
		scEntry("1m", "machine-ac-loss", sched1), ""},
	{"a desync arm that needs it", scSchedule("needs: [desync]\n",
		scEntry("1m", "desync-arm", "{controller: bmc, effect: x}")), ""},
	{"a step's schedule-add of an act that needs it", scHead + "needs: [desync]\nsteps:\n  - operator: " +
		"{act: schedule-add, body: {after: 1m, act: desync-arm, body: {controller: bmc, effect: x}}}\n", ""},
	{"a parameter, a role and the root in a body", scSchedule("roles: [manager]\nwith: {f: feed-a}\n",
		scEntry("1m", "machine-ac-loss", "{feed: \"{f}\", at: \"{manager}\", r: \"{root}\"}")), ""},
}

func TestScenarioSchedule(t *testing.T) {
	// The refusals are TestScenarioRefusals' rows.
	t.Run("T-MODEL-437", func(t *testing.T) {
		for _, c := range scScheduleAccepted {
			t.Run(c.name, func(t *testing.T) {
				if _, err := scenariofile.Read([]byte(c.body)); err != nil {
					t.Errorf("Read = %v, want it read", err)
				}
			})
		}
	})
}

func TestScheduleOf(t *testing.T) {
	t.Run("T-MODEL-438", func(t *testing.T) {
		head := "roles: [manager]\nwith: {feed: feed-a, n: 3}\nmachines: {m1: {with: {feed: feed-b}}}\n"
		s, err := scenariofile.Read([]byte(scSchedule(head,
			scEntry("90s", "machine-ac-loss", "{feed: \"{feed}\", at: \"{manager}\", n: \"{n}\", r: \"{root}\"}")+
				scEntry("0s", "machine-ac-restore", "{feed: \"{feed}\"}"))))
		if err != nil {
			t.Fatal(err)
		}
		roles := map[string]string{"manager": "/redfish/v1/Managers/1"}
		for machine, feed := range map[string]string{"m1": "feed-b", "m2": "feed-a", "": "feed-a"} {
			got, err := s.ScheduleOf(machine, roles)
			want := []scenariofile.Scheduled{{After: 90 * time.Second, Act: "machine-ac-loss", Body: []byte(fmt.Sprintf(
				`{"feed":%q,"at":"/redfish/v1/Managers/1","n":3,"r":"/redfish/v1"}`, feed))},
				{After: 0, Act: "machine-ac-restore", Body: []byte(fmt.Sprintf(`{"feed":%q}`, feed))}}
			if err != nil || fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
				t.Errorf("ScheduleOf(%q) = %q, %v; want the entries in file order with the machine's values: %q", machine, got,
					err, want)
			}
		}
		t.Run("a role the machine lacks is refused, with nothing quoted", func(t *testing.T) {
			if got, err := s.ScheduleOf("m1", nil); err == nil || got != nil {
				t.Errorf("ScheduleOf with no role = %q, %v; want a refusal", got, err)
			}
		})
		t.Run("a scenario with no schedule gives none", func(t *testing.T) {
			plain, err := scenariofile.Read([]byte(scSteps("  - bundle: {bundle: b}\n")))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := plain.ScheduleOf("m1", nil); err != nil || len(got) != 0 {
				t.Errorf("ScheduleOf = %q, %v; want none", got, err)
			}
		})
	})
}
