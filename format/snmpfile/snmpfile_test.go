// SPDX-License-Identifier: BSD-3-Clause

package snmpfile_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/snmpfile"
)

func shipped(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile("../../testing/roost/snmp/strip.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func read(text string) (*snmpfile.Table, error) { return snmpfile.Read([]byte(text), nil) }

func TestTheTableThatWeShip(t *testing.T) {
	table, err := read(shipped(t))
	if err != nil {
		t.Fatal(err)
	}
	outlets := table.Tables["1.3.6.1.4.1.32473.1.1.3"]
	command := outlets.Columns["6"]
	if table.From != "invented" || len(table.Objects) != 7 || len(table.Tables) != 2 || outlets.Each != "/pdu/outlets" ||
		command.Read != "on" || !reflect.DeepEqual(command.Words, map[string]int32{"true": 1, "false": 2}) ||
		table.Objects["1.3.6.1.4.1.32473.1.1.1.3.0"].Count != "/pdu/outlets" || *outlets.Columns["5"].Times != 1000 {
		t.Errorf("%+v", table)
	}
	cycle := command.Write["3"]
	if len(cycle) != 2 || cycle[0].Do != "feed-off" || cycle[0].Delay() != 0 || cycle[1].After != snmpfile.AfterCycle ||
		cycle[1].Body["of"] != "{name}/{index}" {
		t.Errorf("a cycle: %+v", cycle)
	}
	// As JSON it says the same, and stands the same check.
	data, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	var again snmpfile.Table
	if err := json.Unmarshal(data, &again); err != nil || again.Check() != nil || !reflect.DeepEqual(&again, table) {
		t.Errorf("as JSON: %v, %v", err, again.Check())
	}
}

const small = `apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.6.1.1: {name: a, type: integer, read: /feed/watts}
tables:
  1.3.6.1.2:
    name: t
    each: /pdu/outlets
    columns:
      1: {name: b, type: integer, read: watts, words: {true: 1}, write: {1: [{do: feed-on, body: {of: "{name}/{index}"}}]}}
`

// smallFrom is small from the first s on.
func smallFrom(s string) string {
	_, after, _ := strings.Cut(small, s)
	return s + after
}

func TestRefused(t *testing.T) {
	if _, err := read(small); err != nil {
		t.Fatal(err)
	}
	const object, column = "read: /feed/watts", "read: watts, words: {true: 1}"
	at, in := "/objects/1.3.6.1.1", "/tables/1.3.6.1.2/columns/1"
	for name, c := range map[string]struct{ from, to, says string }{
		"no from":             {"from: invented", "from: guessed", "/from: "},
		"nothing":             {smallFrom("objects:"), "", "/objects: no object and no table"},
		"not an OID":          {"1.3.6.1.1:", "1.3.x:", "/objects/1.3.x: not an OID"},
		"a dot in front":      {"1.3.6.1.1:", ".1.3.6:", "not an OID"},
		"a zero in front":     {"1.3.6.1.1:", "1.3.06:", "not an OID"},
		"one part":            {"1.3.6.1.1:", "\"1\":", "not an OID"},
		"a root of 3":         {"1.3.6.1.1:", "3.1:", "not an OID"},
		"a second part of 40": {"1.3.6.1.1:", "1.40:", "not an OID"},
		"129 parts":           {"1.3.6.1.1:", "1.3" + strings.Repeat(".1", 127) + ":", "not an OID"},
		"a part past 32 bits": {"1.3.6.1.1:", "1.3.4294967296:", "not an OID"},
		"one in another":      {"1.3.6.1.1:", "1.3.6.1.2.7:", "within"},
		"one of a table":      {"1.3.6.1.1:", "1.3.6.1.2:", "within"},
		"no name":             {"name: a, ", "", at + "/name: "},
		"a name twice":        {"name: b,", "name: a,", in + "/name: "},
		"another type":        {"name: a, type: integer", "name: a, type: float", at + "/type: "},
		"nothing to show":     {", " + object, "", at + ": it has one of value, read and count"},
		"two things to show":  {object, object + ", value: 1", at + ": it has one of value, read and count"},
		"a relative pointer":  {object, "read: feed/watts", at + "/read: "},
		"an absolute column":  {"read: watts", "read: /watts", in + "/read: "},
		"an empty step":       {object, "read: /feed//watts", at + "/read: "},
		"a bad escape":        {object, "read: /feed~2", at + "/read: "},
		"a count of text":     {"type: integer, " + object, "type: text, count: /pdu/outlets", at + "/count: "},
		"times of nothing":    {object, object + ", times: 0", at + "/times: "},
		"times of a value":    {object, "value: 1, times: 2", at + "/times: "},
		"times of text":       {"type: integer, " + object, "type: text, " + object + ", times: 2", at + "/times: "},
		"words of a gauge":    {"type: integer, " + column, "type: gauge, " + column, in + "/words: "},
		"words and times":     {column, column + ", times: 2", in + "/words: "},
		"words of nothing":    {column, "read: watts, words: {}", in + "/words: "},
		"a word True":         {"{true: 1}", "{True: 1}", in + "/words: true and false are written small"},
		"a word FALSE":        {"{true: 1}", "{true: 1, FALSE: 2}", in + "/words: true and false are written small"},
		"a value too large":   {object, "value: 2147483648", at + "/value: "},
		"a gauge below none":  {"type: integer, " + object, "type: gauge, value: -1", at + "/value: "},
		"a value of no OID":   {"type: integer, " + object, "type: oid, value: x", at + "/value: "},
		"an index of one":     {object, "value: \"{index}\"", at + "/value: "},
		"uptime in text":      {"type: integer, " + object, "type: text, value: \"{up}\"", at + "/value: "},
		"an open brace":       {"type: integer, " + object, "type: text, value: \"{name\"", at + "/value: "},
		"writes of a gauge":   {"type: integer, read: watts, words: {true: 1}", "type: gauge, read: watts", in + "/write: "},
		"a number not one":    {"write: {1:", "write: {one:", in + "/write/one: "},
		"no act":              {"[{do: feed-on, body: {of: \"{name}/{index}\"}}]", "[]", in + "/write/1: "},
		"an act of no word":   {"do: feed-on", "do: \"feed on\"", in + "/write/1/0/do: "},
		"a time that is none": {"do: feed-on", "after: soon, do: feed-on", in + "/write/1/0/after: "},
		"a wait of no name":   {"do: feed-on", `after: "{wait}", do: feed-on`, in + "/write/1/0/after: "},
		"a time before":       {"do: feed-on", "after: -1s, do: feed-on", in + "/write/1/0/after: "},
		"another placeholder": {"{name}/{index}", "{thing}", in + "/write/1/0/body: "},
		"a column 0":          {"      1: {name: b", "      0: {name: b", "/tables/1.3.6.1.2/columns/0: "},
		"no column":           {smallFrom("    columns:"), "    columns: {}\n", "/columns: "},
		"each not a pointer":  {"each: /pdu/outlets", "each: pdu", "/tables/1.3.6.1.2/each: "},
		"another key":         {"name: a,", "name: a, unit: W,", "unknown field"},
		"too deep":            {"{of: \"{name}/{index}\"}", "{of: {a: {b: {c: {d: {e: 1}}}}}}", "nested"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(small, c.from) {
				t.Fatalf("no %q to change", c.from)
			}
			_, err := read(strings.Replace(small, c.from, c.to, 1))
			if !errors.Is(err, snmpfile.ErrInvalid) && (err == nil || c.says != "unknown field" && c.says != "nested") ||
				!strings.Contains(err.Error(), c.says) {
				t.Errorf("%v, not %q", err, c.says)
			}
		})
	}
}

// An object that is there once is at an OID that ends in .0. One that is written out beside another column of its row is a
// cell of a table, and ends in its index.
func TestNoticesOfAnOIDWithoutZero(t *testing.T) {
	text := func(oids ...string) *snmpfile.Table {
		of := &snmpfile.Table{Objects: map[string]snmpfile.Object{}}
		for _, o := range oids {
			of.Objects[o] = snmpfile.Object{}
		}
		return of
	}
	says := text("1.3.6.1.2.1.1.5", "1.3.6.1.2.1.1.3.0", "1.3.6.1.2.1.1.6").Notices()
	if len(says) != 2 || !strings.HasPrefix(says[0], "/objects/1.3.6.1.2.1.1.5: ") ||
		!strings.HasPrefix(says[1], "/objects/1.3.6.1.2.1.1.6: ") {
		t.Errorf("of scalars without .0: %q", says)
	}
	if says := text("1.3.6.1.4.1.32473.2.1.1.7", "1.3.6.1.4.1.32473.2.1.2.7").Notices(); len(says) != 0 {
		t.Errorf("of the cells of a row: %q", says)
	}
}

// A table may wait as long as the thing takes to power-cycle.
func TestAfterTheCycle(t *testing.T) {
	if _, err := read(strings.Replace(small, "do: feed-on", `after: "{cycle}", do: feed-on`, 1)); err != nil {
		t.Error(err)
	}
}
