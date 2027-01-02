// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/snmpfile"
)

const managed = head + `kinds:
  pdus:
    strip: {from: invented, outlets: 4, manage: {maker: Example, model: Strip-24, partNumber: EX-1, firmware: "1.0",
      outletType: IEC_60320_C13, switched: true, snmp: strip}}
pdus: {"p{1..2}": {kind: strip, serial: "S{1..2}", label: "rack {1..2}"}, bare: {kind: strip}}
stands: {devices: {x: {device: node, feeds: [p1, p2]}}}
`

// withTables is a lookup that has the shipped table as strip.
func withTables(t *testing.T) plantfile.Lookup {
	t.Helper()
	r := testRoost(t)
	return plantfile.Lookup{Hall: r.Hall, Device: r.Device, SNMP: func(name string) (*snmpfile.Table, error) {
		if name != "strip" {
			return nil, layoutfile.ErrAbsent
		}
		return r.SNMPTable(name)
	}}
}

// What a PDU kind says of its management, what one PDU is called, and the tables that the plant then carries.
func TestManagedPDUs(t *testing.T) {
	file, err := plantfile.Read([]byte(managed), nil, withTables(t))
	if err != nil {
		t.Fatal(err)
	}
	p, err := file.With(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := plantfile.Manage{Maker: "Example", Model: "Strip-24", PartNumber: "EX-1", Firmware: "1.0",
		OutletType: "IEC_60320_C13", Switched: true, CycleSeconds: 5, SNMP: "strip"}
	eq(t, "manage", *p.Kinds.PDUs["strip"].Manage, want)
	eq(t, "the second", p.PDUs["p2"], plantfile.PDU{Kind: "strip", Serial: "S2", Label: "rack 2"})
	eq(t, "one with neither", p.PDUs["bare"], plantfile.PDU{Kind: "strip"})
	if !slices.Contains(p.Filled, layoutfile.Filled{Place: "kinds/pdus/strip/manage/cycleSeconds", Is: 5}) {
		t.Errorf("filled: %v", p.Filled)
	}
	if len(p.SNMP) != 1 || p.SNMP["strip"].From != "invented" {
		t.Errorf("the tables: %v", p.SNMP)
	}
	again, err := plantfile.Decode(bytes.NewReader(asJSON(t, p)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(asJSON(t, again), asJSON(t, p)) {
		t.Error("it is not the same from JSON")
	}

	for name, c := range map[string]struct {
		change func(m map[string]any)
		says   string
	}{
		"a table that is none": {func(m map[string]any) { member(m, "snmp", "strip").(map[string]any)["from"] = "guessed" },
			"/snmp/strip/from: "},
		"a table that is gone": {func(m map[string]any) { delete(m, "snmp") }, "/kinds/pdus/strip/manage/snmp: no table"},
		"a table of no kind": {func(m map[string]any) {
			tables := member(m, "snmp").(map[string]any)
			tables["other"] = tables["strip"]
		}, "/snmp/other: "},
	} {
		var as map[string]any
		if err := json.Unmarshal(asJSON(t, p), &as); err != nil {
			t.Fatal(err)
		}
		c.change(as)
		data, err := json.Marshal(as)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plantfile.Decode(bytes.NewReader(data)); !errors.Is(err, plantfile.ErrInvalid) ||
			!strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, not %q", name, err, c.says)
		}
	}
}

func TestManageRefused(t *testing.T) {
	const at = "/kinds/pdus/strip/manage"
	long := strings.Repeat("x", 65)
	for name, c := range map[string]struct{ from, to, says string }{
		"no such table":        {"snmp: strip", "snmp: other", at + "/snmp: no table of that name"},
		"a table's path":       {"snmp: strip", "snmp: ../strip", at + "/snmp: no table of that name"},
		"a cycle below none":   {"switched: true,", "switched: true, cycleSeconds: -1,", at + "/cycleSeconds: "},
		"a cycle past an hour": {"switched: true,", "switched: true, cycleSeconds: 3601,", at + "/cycleSeconds: "},
		"a cycle of no switch": {"switched: true,", "cycleSeconds: 5,", at + "/cycleSeconds: "},
		"a long maker":         {"maker: Example", "maker: " + long, at + "/maker: "},
		"a line in a model":    {"model: Strip-24", "model: \"a\\nb\"", at + "/model: "},
		"a long serial":        {"\"S{1..2}\"", long, "/serial: "},
		"serials short":        {"\"S{1..2}\"", "\"S{1..3}\"", "/serial: a range that does not pair"},
		"a long label":         {"\"rack {1..2}\"", long, "/label: "},
		"another member":       {"maker: Example", "colour: red", "unknown field"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := plantfile.Read([]byte(strings.Replace(managed, c.from, c.to, 1)), nil, withTables(t))
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v, not %q", err, c.says)
			}
		})
	}
	// A lookup that has no tables at all.
	_, err := readPlant(managed)
	if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), at+"/snmp: no table") {
		t.Errorf("no tables: %v", err)
	}
}
