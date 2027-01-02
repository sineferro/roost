// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
)

const snmpStrip = `apiVersion: roost/v1
kind: SNMPTable
from: published
objects:
  1.3.6.1.1.0: {name: watts, type: gauge, read: /feed/watts}
`

func TestSNMPTables(t *testing.T) {
	wrong := strings.Replace(snmpStrip, "type: gauge", "type: float", 1)
	dir := made(t, map[string]string{"snmp/strip.yaml": snmpStrip, "snmp/bad.yaml": wrong})
	r, err := roostdir.Open(dir)
	testkit.Must(t, err)
	defer r.Close()
	if s, err := r.SNMPTable("strip"); err != nil || s.Objects["1.3.6.1.1.0"].Name != "watts" {
		t.Errorf("SNMPTable = %+v, %v", s, err)
	}
	const want = "roost: snmp/bad.yaml is not a valid SNMP table: line 5: /objects/1.3.6.1.1.0/type: not a type of an object"
	if _, err := r.SNMPTable("bad"); err == nil || err.Error() != want {
		t.Errorf("SNMPTable = %v, want %q", err, want)
	}
	for _, name := range []string{"none", "../snmp/strip", ""} {
		if s, err := r.SNMPTable(name); s != nil || err == nil || !strings.Contains(err.Error(), "is missing") {
			t.Errorf("SNMPTable(%q) = %v, %v", name, s, err)
		}
	}
}

func TestCheckSNMPTables(t *testing.T) {
	ch, err := checked(t, made(t, map[string]string{"snmp/strip.yaml": snmpStrip,
		"snmp/own.yaml": strings.Replace(snmpStrip, "published", "invented", 1)}))
	testkit.Must(t, err)
	if len(ch.Notices()) != 0 {
		t.Errorf("Notices = %q", ch.Notices())
	}
	ch, err = checked(t, made(t, map[string]string{"snmp/strip.yaml": strings.Replace(snmpStrip, "1.1.0:", "1.1:", 1)}))
	testkit.Must(t, err)
	if n := ch.Notices(); len(n) != 1 || !strings.HasPrefix(n[0], "snmp/strip.yaml: /objects/1.3.6.1.1: ") {
		t.Errorf("of an OID without .0: %q", n)
	}
	for name, files := range map[string]map[string]string{
		"a table that is refused": {"snmp/strip.yaml": "kind: SNMPTable\n"},
		"a file of another name":  {"snmp/strip.mib": snmpStrip},
	} {
		if _, err := checked(t, made(t, files)); err == nil || !strings.Contains(err.Error(), "snmp") {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Cleanup(roostdir.SetMaxSNMPTables(1))
	if _, err := checked(t, made(t, map[string]string{"snmp/a.yaml": snmpStrip, "snmp/b.yaml": snmpStrip})); err == nil ||
		!strings.Contains(err.Error(), "snmp holds more entries than allowed") {
		t.Errorf("two tables where one is allowed: %v", err)
	}
}

// A plant's PDUs name tables of the roost. One that is refused is refused as its own file.
func TestPlantNamesATable(t *testing.T) {
	const plant = `apiVersion: roost/v1
kind: Plant
kinds: {pdus: {strip: {from: published, outlets: 2, manage: {snmp: strip}}}}
pdus: {p1: {kind: strip}}
`
	if _, err := checked(t, made(t, map[string]string{"plants/p.yaml": plant, "snmp/strip.yaml": snmpStrip})); err != nil {
		t.Fatal(err)
	}
	for want, files := range map[string]map[string]string{
		"plants/p.yaml is not a valid plant": {"plants/p.yaml": plant},
		"snmp/strip.yaml is not a valid SNMP table": {"plants/p.yaml": plant,
			"snmp/strip.yaml": strings.Replace(snmpStrip, "gauge", "float", 1)},
	} {
		if _, err := checked(t, made(t, files)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, not %q", err, want)
		}
	}
}
