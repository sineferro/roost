// SPDX-License-Identifier: BSD-3-Clause

package machines_test

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/testing/machines"
)

// asked names the needs TestAsked runs with, in a child run.
const asked = "MACHINES_TEST_ASKED"

// sampled makes TestAsked run Sample in place of Each.
const sampled = "MACHINES_TEST_SAMPLED"

// TestAsked is a case the child runs: Each with the needs asked, each machine's name logged.
func TestAsked(t *testing.T) {
	t.Parallel()
	needs, ok := os.LookupEnv(asked)
	if !ok {
		t.Skip("run as a child of TestEach")
	}
	each := machines.Each
	if _, ok := os.LookupEnv(sampled); ok {
		each = machines.Sample
	}
	each(t, strings.Fields(needs), func(t *testing.T, m *machines.M) { t.Logf("ran: %s", m.Name) })
}

// child runs TestAsked in a new process with needs, and returns its output and exit code.
func child(t *testing.T, needs string, extra ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAsked$", "-test.v", "-test.count=1")
	cmd.Env = append(append(os.Environ(), asked+"="+needs), extra...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return string(out), exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return string(out), 0
}

// ran is the machines a child's case ran on, in order, and those it listed n/a.
func ran(out string) (on, na []string) {
	for _, m := range regexp.MustCompile(`(ran|n/a): (\S+)`).FindAllStringSubmatch(out, -1) {
		if m[1] == "ran" {
			on = append(on, m[2])
		} else {
			na = append(na, m[2])
		}
	}
	return on, na
}

var own = []string{"boot", "cdu", "counted", "desync", "enumerated", "forms", "gpu-node", "host-on", "host", "integrity",
	"kept-target", "leaf", "levels", "limits", "liquid-tray",
	"media", "pair", "plain", "public-rackmount1", "refuse", "relay", "riser-default",
	"riser", "sealed-cdu", "sealed-leaf", "stage", "stepped", "stored", "surface", "update", "uplevels"}

func TestEach(t *testing.T) {
	t.Parallel()
	t.Run("a case runs on every machine it needs nothing of", func(t *testing.T) {
		out, code := child(t, "")
		if on, na := ran(out); code != 0 || !slices.Equal(on, own) || len(na) != 0 {
			t.Errorf("exit %d, ran on %v, n/a %v; want 0 and all of %v", code, on, na, own)
		}
	})
	t.Run("a case runs on the machines whose platform trees switch on the capabilities it needs", func(t *testing.T) {
		out, code := child(t, "staged-settings reset")
		if on, _ := ran(out); code != 0 || !slices.Equal(on, []string{"enumerated", "refuse", "relay", "stage"}) {
			t.Errorf("exit %d, ran on %v; want enumerated, refuse, relay and stage", code, on)
		}
	})
	t.Run("a case runs on the machines with all it needs, the rest listed n/a", func(t *testing.T) {
		out, code := child(t, "relay ports")
		on, na := ran(out)
		if code != 0 || !slices.Equal(on, []string{"relay"}) || len(na) != len(own)-1 || !slices.Contains(na, "plain") {
			t.Errorf("exit %d, ran on %v, n/a %v; want relay alone, the rest n/a", code, on, na)
		}
		if !strings.Contains(out, "machine=relay") {
			t.Errorf("no subtest named for the machine:\n%s", out)
		}
	})
	t.Run("a case no machine has the needs of fails, on no machine", func(t *testing.T) {
		out, code := child(t, "plain reset")
		if on, _ := ran(out); code == 0 || len(on) != 0 || !strings.Contains(out, "no machine has [plain reset]") {
			t.Errorf("exit %d, ran on %v; want a failure naming the needs:\n%s", code, on, out)
		}
	})
}

func TestSample(t *testing.T) {
	t.Parallel()
	sample := func(needs string) (string, int) { return child(t, needs, sampled+"=1") }
	t.Run("a case runs on the first machine of each family, and no other is listed", func(t *testing.T) {
		out, code := sample("platform")
		if on, na := ran(out); code != 0 || !slices.Equal(on, []string{"boot", "counted", "gpu-node", "host-on", "levels", "pair",
			"relay", "riser-default"}) || len(na) != 0 {
			t.Errorf("exit %d, ran on %v, n/a %v; want 0, boot, counted, gpu-node, host-on, levels, pair, relay and "+
				"riser-default, none listed", code, on, na)
		}
	})
	t.Run("a family's first is its first machine with the needs", func(t *testing.T) {
		out, code := sample("staged-settings")
		if on, _ := ran(out); code != 0 || !slices.Equal(on, []string{"enumerated", "relay"}) {
			t.Errorf("exit %d, ran on %v; want enumerated and relay", code, on)
		}
	})
	t.Run("a case one family alone meets runs on its first machine alone", func(t *testing.T) {
		out, code := sample("relays")
		if on, _ := ran(out); code != 0 || !slices.Equal(on, []string{"pair"}) {
			t.Errorf("exit %d, ran on %v; want pair alone", code, on)
		}
	})
	t.Run("a case no machine has the needs of fails, on no machine", func(t *testing.T) {
		out, code := sample("plain reset")
		if on, _ := ran(out); code == 0 || len(on) != 0 || !strings.Contains(out, "no machine has [plain reset]") {
			t.Errorf("exit %d, ran on %v; want a failure naming the needs:\n%s", code, on, out)
		}
	})
}

// Named reads the module's own machines, and a name none has fails the case.
func TestNamedIsOwn(t *testing.T) {
	t.Parallel()
	if m := machines.Named(t, "plain"); m.Name != "plain" {
		t.Errorf("Named plain = %q", m.Name)
	}
	if !fails(func(tb testing.TB) { machines.Named(tb, "absent") }) {
		t.Error("a name no machine has did not fail the case")
	}
}

// The lookups, as the test roost's machine files give them. A machine without the resource answers "".
func TestLookups(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		machine                                  string
		system, chassis, manager, inventory, rel string
	}{
		{"plain", system, chassis, manager, "", ""},
		{"relay", system, chassis, manager, inventory + "BMC", "/redfish/v1/Systems/Board_0"},
		{"forms", "/redfish/v1/Systems/Self", "/redfish/v1/Chassis/Enclosure", "/redfish/v1/Managers/BMC", "", ""},
		{"levels", "/redfish/v1/Systems/Self", "/redfish/v1/Chassis/Self", "", inventory + "Active", ""},
		{"boot", system, "", "", "", ""},
		{"media", system, "", manager, "", ""},
	} {
		t.Run(c.machine, func(t *testing.T) {
			m := ours(t, c.machine)
			got := [...]string{m.System(), m.Chassis(), m.Manager(), m.Inventory(), m.Relayed(0)}
			if want := [...]string{c.system, c.chassis, c.manager, c.inventory, c.rel}; got != want {
				t.Errorf("System, Chassis, Manager, Inventory, Relayed(0) = %q, want %q", got, want)
			}
		})
	}
}

func TestLookupsByIndex(t *testing.T) {
	t.Parallel()
	relay, plain := ours(t, "relay"), ours(t, "plain")
	for _, c := range []struct {
		name, got, want string
	}{
		{"Ports(0)", relay.Ports(0), ports + "Link_0"},
		{"Ports(1)", relay.Ports(1), ports + "Link_1"},
		{"Ports(2) is the first accelerator's last", relay.Ports(2), ports + "Link_2"},
		{"Ports(3) is the next accelerator's", relay.Ports(3), "/redfish/v1/Systems/Board_0/Processors/Accel_2/Ports/Link_0"},
		{"Ports(21) is past the last", relay.Ports(21), ""},
		{"Ports(-1)", relay.Ports(-1), ""},
		{"Relayed(1) is past the last", relay.Relayed(1), ""},
		{"Relayed(-1)", relay.Relayed(-1), ""},
		{"a machine with no port", plain.Ports(0), ""},
		{"Path of a schema, by index", relay.Path("ComputerSystem", 1), "/redfish/v1/Systems/Board_0"},
		{"Path of a schema the machine does not build", plain.Path("Port", 0), ""},
		{"Behind a processor is the relayed one", relay.Behind("Processor", 0), "/redfish/v1/Systems/Board_0/Processors/Accel_1"},
		{"Path of a processor is the BMC's first", relay.Path("Processor", 0), "/redfish/v1/Systems/1/Processors/1"},
		{"Behind past the last", relay.Behind("Processor", 7), ""},
		{"Behind on a machine with no relay", plain.Behind("ComputerSystem", 0), ""},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

// crafted is a machine whose relayed controller is listed first, and whose switch adds a second system.
func crafted(t *testing.T) *machines.M {
	t.Helper()
	m, err := machinefile.Read([]byte(`apiVersion: roost/v1
kind: Machine
family: plain
switches: [more]
styles: {bmc: {}, far: {}}
hostOff: {dark: [far], status: 503, form: empty}
errors: {empty: {}}
resources:
  - {path: /redfish/v1/Systems/Far, style: far, allow: GET, build: ComputerSystem, version: v1_29_0, body: {Name: Far}}
  - {path: /redfish/v1/Systems/Near, style: bmc, allow: GET, build: ComputerSystem, version: v1_29_0, body: {Name: Near}}
  - {path: /redfish/v1/Systems/Extra, when: [more], style: bmc, allow: GET, build: ComputerSystem, version: v1_29_0,
    body: {Name: Extra}}
`))
	if err != nil {
		t.Fatal(err)
	}
	return &machines.M{Name: "crafted", Machine: m}
}

func TestLookupsByOwner(t *testing.T) {
	t.Parallel()
	m := crafted(t)
	for _, c := range []struct{ name, got, want string }{
		{"System skips the relayed controller's", m.System(), "/redfish/v1/Systems/Near"},
		{"Relayed is the relayed controller's", m.Relayed(0), "/redfish/v1/Systems/Far"},
		{"Path takes the file's order, whoever owns", m.Path("ComputerSystem", 0), "/redfish/v1/Systems/Far"},
		{"a switch's resources are not in the default variant", m.Path("ComputerSystem", 2), ""},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

// What a machine has is derived from its shape: the test roost's relay machine has all five features, and no other
// machine has one.
func TestHasDerived(t *testing.T) {
	t.Parallel()
	five := []string{"relay", "ports", "sensors", "metric-report", "host-off"}
	for name, want := range map[string]bool{"relay": true, "plain": false, "boot": false, "forms": false, "levels": false,
		"media": false, "enumerated": false, "refuse": false, "stage": false, "stored": false} {
		m := ours(t, name)
		for _, feature := range five {
			if got := m.Has(feature); got != want {
				t.Errorf("%s: Has(%s) = %v, want %v", name, feature, got, want)
			}
		}
	}
	if got := ours(t, "relay").RelayID(t); got != "satellite" {
		t.Errorf("relay's RelayID = %q, want the one controller its family relays", got)
	}
	if got := ours(t, "plain").RelayID(t); got != "" {
		t.Errorf("plain's RelayID = %q, want none", got)
	}
}

func TestHasPlatform(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"relay": true, "plain": false} {
		if got := ours(t, name).Has(machines.Platform); got != want {
			t.Errorf("%s: Has(platform) = %v, want %v", name, got, want)
		}
	}
	if m := crafted(t); m.Has(machines.Platform) {
		t.Error("a machine naming no platform has the platform")
	}
}

// A resource below another of its kind is that one's settings object: no member of the relayed controller, though a
// resource of the machine.
func TestBehindSkipsSettings(t *testing.T) {
	t.Parallel()
	m, err := machinefile.Read([]byte(`apiVersion: roost/v1
kind: Machine
family: plain
styles: {bmc: {}, far: {}}
hostOff: {dark: [far], status: 503, form: empty}
errors: {empty: {}}
resources:
  - {path: /redfish/v1/Systems/Far, style: far, allow: GET, build: ComputerSystem, version: v1_29_0, body: {Name: Far}}
  - {path: /redfish/v1/Systems/Far/Settings, style: far, allow: GET, build: ComputerSystem, version: v1_29_0, body: {Name: S}}
  - {path: /redfish/v1/Systems/Other, style: far, allow: GET, build: ComputerSystem, version: v1_29_0, body: {Name: Other}}
`))
	if err != nil {
		t.Fatal(err)
	}
	crafted := &machines.M{Name: "settings", Machine: m}
	for _, c := range []struct{ name, got, want string }{
		{"the first member", crafted.Behind("ComputerSystem", 0), "/redfish/v1/Systems/Far"},
		{"the second member skips the settings object", crafted.Behind("ComputerSystem", 1), "/redfish/v1/Systems/Other"},
		{"the settings object is still a resource", crafted.Path("ComputerSystem", 1), "/redfish/v1/Systems/Far/Settings"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}
