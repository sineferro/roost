// SPDX-License-Identifier: BSD-3-Clause

package variables_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/variables"
)

// The file that is printed to begin from is one that is read, and says of each variable what it is.
func TestValuesReadBack(t *testing.T) {
	got, err := variables.ParseValues(aMap().Values())
	want := map[string]string{"bmc.mac": "02:00:5e:12:34:56", "bmc.ipv6": "fe80::5eff:fe12:3456", "gpu1.serial": "S1A2B3C4",
		"bmc.host": "host-s1a2b3c4"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("it is read as %v (%v)", got, err)
	}
}

// What follows from a variable changes with it, unless it is given too.
func TestValuesFollow(t *testing.T) {
	for _, c := range []struct {
		given map[string]string
		want  string
	}{
		{map[string]string{"bmc.mac": "02:00:5e:00:00:01"}, "02:00:5e:00:00:01 fe80::5eff:fe00:1 S1A2B3C4 host-s1a2b3c4 00ff"},
		{map[string]string{"gpu1.serial": "ALPHA_7"}, "02:00:5e:12:34:56 fe80::5eff:fe12:3456 ALPHA_7 host-alpha-7 00ff"},
		{map[string]string{"gpu1.serial": "ALPHA7", "bmc.host": "oak"}, "02:00:5e:12:34:56 fe80::5eff:fe12:3456 ALPHA7 oak 00ff"},
	} {
		vars, err := aMap().With(c.given)
		var got []string
		for _, v := range vars {
			got = append(got, v.Value)
		}
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%v gives %q (%v), want %q", c.given, got, err, c.want)
		}
	}
}

// The names that follow from one serial number are of two hosts, each no longer than a host's name may be.
func TestValuesFollowApart(t *testing.T) {
	m := aMap()
	for _, name := range []string{"node.host", "rack.host"} {
		m.Variables = append(m.Variables, variables.Variable{Name: name, Kind: variables.Host, Value: "x-" + name[:4],
			From: "gpu1.serial", Rule: variables.RuleOf(variables.Host, "")})
	}
	for _, serial := range []string{"ALPHA_7", strings.Repeat("a7", 60), strings.Repeat("a", 57) + strings.Repeat("_7", 9)} {
		vars, err := m.With(map[string]string{"gpu1.serial": serial, "rack.host": "host-alpha-7-2"})
		if err != nil {
			t.Fatalf("%s: %v", serial, err)
		}
		for _, v := range vars {
			if v.Kind == variables.Host && (v.Takes(v.Value) != nil || !strings.HasPrefix(v.Value, "host-a") ||
				strings.HasSuffix(v.Value, "-") || strings.Contains(v.Value, "--")) {
				t.Errorf("%s has become %q", v.Name, v.Value)
			}
		}
	}
}

// A length is told only of a value that is held to it.
func TestRuleOf(t *testing.T) {
	if r := variables.RuleOf(variables.IP, "192.0.2.254"); r != (variables.Rule{}) {
		t.Errorf("an address is said to be held to %+v", r)
	}
	if r := variables.RuleOf(variables.Host, strings.Repeat("a", 70)); r.Max != 70 {
		t.Errorf("a name of 70 bytes may have %d", r.Max)
	}
}

// A value that its variable does not take is refused by the variable's name, and is not said again.
func TestValuesRefused(t *testing.T) {
	for name, values := range map[string][]string{
		"bmc.mac":      {"rvplanted", "03:00:5e:00:00:01", "00:00:00:00:00:00", "02:00:5e:00:00:01:02:03"},
		"bmc.ipv6":     {"rvplanted", "10.1.2.3", "::", "::1", "fe80::1%eth0"},
		"gpu1.serial":  {"", "rv planted", "rv<planted", strings.Repeat("rv", 65)},
		"bmc.host":     {"rv.planted", strings.Repeat("rv", 32)},
		"cert1.sha256": {"rvplanted"},
	} {
		for _, value := range values {
			_, err := aMap().With(map[string]string{name: value})
			if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "planted") {
				t.Errorf("%s: %q: %v", name, value, err)
			}
		}
	}
}
