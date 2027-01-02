// SPDX-License-Identifier: BSD-3-Clause

package snmpview_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/platform/snmpview"
)

// stripDocument is what the test roost's strip reads: a second bank without a breaker, and a third outlet of which little is
// said.
const stripDocument = `{
	"feed": {"watts": 1234.5, "live": true},
	"pdu": {
		"banks": [
			{"watts": 800.4, "amps": 3.4785, "volts": 230.04, "breaker": {"load": 0.217, "open": false}},
			{"watts": 434.1, "amps": 1.89, "volts": 229.5}
		],
		"outlets": [
			{"on": true, "live": true, "watts": 800.4, "amps": 3.4785, "bank": 1},
			{"on": false, "live": false, "watts": 0, "amps": 0, "bank": 2},
			{"on": true, "watts": null}
		]
	}
}`

// enterprise is the strip's own part of the tree, in the OIDs that the tests write as e.
const enterprise = "1.3.6.1.4.1.32473.1"

func full(oid string) string { return strings.Replace(oid, "e.", enterprise+".", 1) }

func oid(t testing.TB, text string) snmp.OID {
	t.Helper()
	if text == "" {
		return nil
	}
	o, err := snmp.ParseOID(full(text))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func say(v snmp.Value) string {
	switch v.Kind() {
	case snmp.KindInteger:
		return fmt.Sprint("integer ", v.Int())
	case snmp.KindGauge:
		return fmt.Sprint("gauge ", v.Uint())
	case snmp.KindCounter:
		return fmt.Sprint("counter ", v.Uint())
	case snmp.KindCounter64:
		return fmt.Sprint("counter64 ", v.Uint())
	case snmp.KindTicks:
		return fmt.Sprint("ticks ", v.Uint())
	case snmp.KindText:
		return "text " + v.Text()
	case snmp.KindObjectID:
		return "oid " + v.ObjectID().String()
	case snmp.KindNoSuchObject:
		return "no object"
	case snmp.KindNoSuchInstance:
		return "no instance"
	}
	return fmt.Sprint("kind ", v.Kind())
}

func short(b snmp.Binding) string {
	return strings.Replace(b.OID.String(), enterprise+".", "e.", 1) + " " + say(b.Value)
}

func decoded(t testing.TB, text string) (doc any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func compiled(t testing.TB, yaml string) *snmpview.Table {
	t.Helper()
	read, err := snmpfile.Read([]byte(yaml), nil)
	if err != nil {
		t.Fatal(err)
	}
	table, err := snmpview.New(read)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func stripYAML(t testing.TB) string {
	t.Helper()
	text, err := os.ReadFile("../../testing/roost/snmp/strip.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func strip(t testing.TB) snmp.View {
	t.Helper()
	thing := snmpview.Thing{Name: "r1-a", Document: decoded(t, stripDocument), UpTime: 90 * time.Second}
	return compiled(t, stripYAML(t)).View(thing)
}

// walk is every instance of a view, each after the one before and the same by Get.
func walk(t testing.TB, view snmp.View) (all []string) {
	t.Helper()
	var at snmp.OID
	for {
		b, ok := view.Next(at)
		if !ok {
			return all
		}
		if b.OID.Compare(at) <= 0 {
			t.Fatalf("%s does not follow %s", b.OID, at)
		}
		if got := view.Get(b.OID); say(got) != say(b.Value) {
			t.Fatalf("%s: Get has %s and Next %s", b.OID, say(got), say(b.Value))
		}
		at, all = b.OID, append(all, short(b))
		if len(all) > 10000 {
			t.Fatal("no end")
		}
	}
}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWalk(t *testing.T) {
	same(t, walk(t, strip(t)), []string{
		"1.3.6.1.2.1.1.1.0 text Example Strip-24",
		"1.3.6.1.2.1.1.2.0 oid 1.3.6.1.4.1.32473.1.1",
		"1.3.6.1.2.1.1.3.0 ticks 9000",
		"1.3.6.1.2.1.1.5.0 text r1-a",
		"e.1.1.1.0 gauge 1235",
		"e.1.1.2.0 integer 1",
		"e.1.1.3.0 integer 3",
		"e.1.2.1.1.1 integer 1", "e.1.2.1.1.2 integer 2",
		"e.1.2.1.2.1 gauge 800", "e.1.2.1.2.2 gauge 434",
		"e.1.2.1.3.1 gauge 3479", "e.1.2.1.3.2 gauge 1890",
		"e.1.2.1.4.1 gauge 2300", "e.1.2.1.4.2 gauge 2295",
		"e.1.2.1.5.1 gauge 22",
		"e.1.2.1.6.1 integer 1",
		"e.1.3.1.1.1 integer 1", "e.1.3.1.1.2 integer 2", "e.1.3.1.1.3 integer 3",
		"e.1.3.1.2.1 integer 1", "e.1.3.1.2.2 integer 2",
		"e.1.3.1.3.1 integer 1", "e.1.3.1.3.2 integer 2",
		"e.1.3.1.4.1 gauge 800", "e.1.3.1.4.2 gauge 0",
		"e.1.3.1.5.1 gauge 3479", "e.1.3.1.5.2 gauge 0",
		"e.1.3.1.6.1 integer 1", "e.1.3.1.6.2 integer 2", "e.1.3.1.6.3 integer 1",
	})
}

func TestGet(t *testing.T) {
	view := strip(t)
	for name, c := range map[string]struct{ at, want string }{
		"an object":                {"e.1.1.1.0", "gauge 1235"},
		"a cell":                   {"e.1.3.1.4.1", "gauge 800"},
		"a member that is missing": {"e.1.2.1.5.2", "no instance"},
		"a member that is null":    {"e.1.3.1.4.3", "no instance"},
		"a row past the last":      {"e.1.3.1.4.4", "no instance"},
		"row 0":                    {"e.1.3.1.4.0", "no instance"},
		"an index of two parts":    {"e.1.3.1.4.1.1", "no instance"},
		"a column alone":           {"e.1.3.1.4", "no instance"},
		"another instance":         {"e.1.1.1.1", "no instance"},
		"an object alone":          {"e.1.1.1", "no instance"},
		"below an instance":        {"e.1.1.1.0.0", "no instance"},
		"no column":                {"e.1.3.1.9.1", "no object"},
		"no entry":                 {"e.1.3.2.4.1", "no object"},
		"a table alone":            {"e.1.3", "no object"},
		"between objects":          {"1.3.6.1.2.1.1.4.0", "no object"},
		"before all":               {"1.2", "no object"},
		"after all":                {"2.1", "no object"},
		"nothing":                  {"", "no object"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := say(view.Get(oid(t, c.at))); got != c.want {
				t.Errorf("%s: %s, want %s", c.at, got, c.want)
			}
		})
	}
}

func TestNext(t *testing.T) {
	view := strip(t)
	for name, c := range map[string]struct{ after, want string }{
		"nothing":              {"", "1.3.6.1.2.1.1.1.0 text Example Strip-24"},
		"an object alone":      {"e.1.1.1", "e.1.1.1.0 gauge 1235"},
		"a table":              {"e.1.2", "e.1.2.1.1.1 integer 1"},
		"before the rows":      {"e.1.2.0.5", "e.1.2.1.1.1 integer 1"},
		"the entry":            {"e.1.2.1", "e.1.2.1.1.1 integer 1"},
		"column 0":             {"e.1.2.1.0.7", "e.1.2.1.1.1 integer 1"},
		"a column":             {"e.1.2.1.3", "e.1.2.1.3.1 gauge 3479"},
		"below an instance":    {"e.1.2.1.3.1.9", "e.1.2.1.3.2 gauge 1890"},
		"past the rows":        {"e.1.2.1.3.4294967295", "e.1.2.1.4.1 gauge 2300"},
		"before a missing one": {"e.1.2.1.5.1", "e.1.2.1.6.1 integer 1"},
		"past the columns":     {"e.1.2.1.7", "e.1.3.1.1.1 integer 1"},
		"past the entry":       {"e.1.2.2", "e.1.3.1.1.1 integer 1"},
		"the last of a table":  {"e.1.2.1.6.1", "e.1.3.1.1.1 integer 1"},
	} {
		t.Run(name, func(t *testing.T) {
			b, ok := view.Next(oid(t, c.after))
			if !ok || short(b) != c.want {
				t.Errorf("after %s: %s (%t), want %s", c.after, short(b), ok, c.want)
			}
		})
	}
	for _, after := range []string{"e.1.3.1.6.3", "e.1.3.1.7", "e.1.3.2", "e.2", "2.1"} {
		if b, ok := view.Next(oid(t, after)); ok {
			t.Errorf("after %s: %s", after, short(b))
		}
	}
}

// probe is a table with one of each way to show, for documents that are not what the table means.
const probe = `
apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.1: {name: number, type: gauge, read: /a/b}
  1.3.2: {name: word, type: integer, read: /a/c, words: {true: 1, "up": 2, 1.5: 3}}
  1.3.3: {name: text, type: text, read: /a/d}
  1.3.4: {name: object, type: oid, read: /a/e}
  1.3.5: {name: count, type: integer, count: /a/f}
  1.3.6: {name: element, type: integer, read: /a/f/1}
  1.3.7: {name: escaped, type: integer, read: /a~1b/~0c}
tables:
  1.3.8:
    name: rows
    each: /a/f
    columns:
      1: {name: cell, type: integer, read: x/y}
`

func shown(t *testing.T, document any) []string {
	t.Helper()
	return walk(t, compiled(t, probe).View(snmpview.Thing{Document: document}))
}

func TestDocument(t *testing.T) {
	for name, c := range map[string]struct {
		document string
		want     []string
	}{
		"as meant": {`{"a": {"b": 1, "c": "up", "d": "x", "e": "1.3.6", "f": [{"x": {"y": 4}}, 5]}, "a/b": {"~c": 6}}`,
			[]string{"1.3.1 gauge 1", "1.3.2 integer 2", "1.3.3 text x", "1.3.4 oid 1.3.6", "1.3.5 integer 2",
				"1.3.6 integer 5", "1.3.7 integer 6", "1.3.8.1.1.1 integer 4"}},
		"a bool as a word":   {`{"a": {"c": true}}`, []string{"1.3.2 integer 1"}},
		"a number as a word": {`{"a": {"c": 1.5}}`, []string{"1.3.2 integer 3"}},
		"no such word":       {`{"a": {"c": "down"}}`, nil},
		"a list as a word":   {`{"a": {"c": [true]}}`, nil},
		"empty":              {`{}`, nil},
		"null":               {`null`, nil},
		"a list":             {`[1, 2]`, nil},
		"a number":           {`7`, nil},
		"nulls":              {`{"a": {"b": null, "c": null, "d": null, "e": null, "f": null}}`, nil},
		"other kinds":        {`{"a": {"b": "1", "d": 1, "e": 1, "f": "two"}}`, nil},
		"other kinds again":  {`{"a": {"b": true, "d": {}, "e": [], "f": 3}}`, nil},
		"no OIDs":            {`{"a": {"e": "x.y"}}`, nil},
		"an OID of one part": {`{"a": {"e": "1"}}`, nil},
		"an OID of no root":  {`{"a": {"e": "3.1"}}`, nil},
		"an OID of arc 40":   {`{"a": {"e": "1.40"}}`, nil},
		"an object counted":  {`{"a": {"f": {"0": 1, "2": 3}}}`, []string{"1.3.5 integer 2"}},
	} {
		t.Run(name, func(t *testing.T) { same(t, shown(t, decoded(t, c.document)), c.want) })
	}
	t.Run("a number kept as it was written", func(t *testing.T) {
		same(t, shown(t, map[string]any{"a": map[string]any{"c": json.Number("1.5")}}), []string{"1.3.2 integer 3"})
	})
	t.Run("a document that was never JSON", func(t *testing.T) {
		same(t, shown(t, map[string]any{"a": map[string]any{"b": 1, "f": []int{1}}}), nil)
	})
}

// Only an object whose OID ends in 0 is the instance of one above it, whose other names are that one's.
func TestNoObjectBeside(t *testing.T) {
	if got := say(compiled(t, probe).View(snmpview.Thing{}).Get(oid(t, "1.3.0"))); got != "no object" {
		t.Error(got)
	}
}

// A step into a list is its number as JSON pointers write it.
func TestListSteps(t *testing.T) {
	for _, step := range []string{"01", "+1", "-1", "2", "x"} {
		view := compiled(t, strings.Replace(probe, "/a/f/1", "/a/f/"+step, 1)).View(
			snmpview.Thing{Document: decoded(t, `{"a": {"f": [1, 2]}}`)})
		if got := say(view.Get(oid(t, "1.3.6"))); got != "no instance" {
			t.Errorf("/a/f/%s: %s", step, got)
		}
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct {
		of, times string
		value     any
		want      string
	}{
		{"integer", "", 2.5, "integer 3"},
		{"integer", "", -2.5, "integer -3"},
		{"integer", "", 2.4, "integer 2"},
		{"integer", "", 3e9, "integer 2147483647"},
		{"integer", "", -3e9, "integer -2147483648"},
		{"integer", "1000", 0.0015, "integer 2"},
		{"gauge", "", -1.0, "gauge 0"},
		{"gauge", "", 5e9, "gauge 4294967295"},
		{"gauge", "100", math.MaxFloat64, "gauge 4294967295"},
		{"counter", "", 5e9, "counter 4294967295"},
		{"counter", "", -5.0, "counter 0"},
		{"ticks", "100", 1.25, "ticks 125"},
		{"ticks", "", 5e9, "ticks 4294967295"},
		{"counter64", "", 5e9, "counter64 5000000000"},
		{"counter64", "", -1.0, "counter64 0"},
		{"counter64", "", 2e19, "counter64 18446744073709551615"},
		{"counter64", "", math.Inf(1), "counter64 18446744073709551615"},
		{"counter64", "", json.Number("18446744073709551614"), "counter64 18446744073709551614"},
		{"counter64", "", json.Number("18446744073709551616"), "counter64 18446744073709551615"},
		{"counter64", "", json.Number("1.5"), "counter64 2"},
		{"counter64", "2", json.Number("3"), "counter64 6"},
		{"gauge", "", json.Number("7"), "gauge 7"},
		{"gauge", "", json.Number("1e999"), "gauge 4294967295"},
		{"integer", "", json.Number("-1e999"), "integer -2147483648"},
		{"integer", "", math.Inf(-1), "integer -2147483648"},
		{"integer", "", math.NaN(), "no instance"},
		{"integer", "", json.Number("seven"), "no instance"},
		{"integer", "", json.Number(""), "no instance"},
	} {
		object := "name: n, type: " + c.of + ", read: /n"
		if c.times != "" {
			object += ", times: " + c.times
		}
		view := compiled(t, "apiVersion: roost/v1\nkind: SNMPTable\nfrom: invented\nobjects:\n  1.3.1: {"+object+"}\n").
			View(snmpview.Thing{Document: map[string]any{"n": c.value}})
		if got := say(view.Get(oid(t, "1.3.1"))); got != c.want {
			t.Errorf("%s times %q of %v: %s, want %s", c.of, c.times, c.value, got, c.want)
		}
	}
}

// TimeTicks wrap, as 500 days do once.
func TestValuesAsWritten(t *testing.T) {
	view := compiled(t, `
apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.1: {name: a, type: integer, value: -7}
  1.3.2: {name: b, type: counter64, value: 18446744073709551615}
  1.3.3: {name: c, type: counter, value: 9}
  1.3.4: {name: d, type: ticks, value: "{uptime}"}
  1.3.5: {name: e, type: text, value: "unit {name}."}
`).View(snmpview.Thing{Name: "{uptime}", UpTime: 500 * 24 * time.Hour})
	same(t, walk(t, view), []string{"1.3.1 integer -7", "1.3.2 counter64 18446744073709551615", "1.3.3 counter 9",
		"1.3.4 ticks 25032704", "1.3.5 text unit {uptime}."})
}

// The rows of an object go by their keys, as a text is an index in SNMP: its length and then its bytes.
func TestRowsByKey(t *testing.T) {
	view := compiled(t, `
apiVersion: roost/v1
kind: SNMPTable
from: invented
tables:
  1.3.1:
    name: t
    each: /of
    columns:
      1: {name: key, type: text, value: "{name}/{index}"}
      2: {name: index, type: gauge, value: "{index}"}
`).View(snmpview.Thing{Name: "n", Document: decoded(t, `{"of": {"b": 1, "12": 1, "a": 1, "`+strings.Repeat("k", 123)+`": 1}}`)})
	same(t, walk(t, view), []string{
		"1.3.1.1.1.1.97 text n/a", "1.3.1.1.1.1.98 text n/b", "1.3.1.1.1.2.49.50 text n/12",
		"1.3.1.1.2.2.49.50 gauge 12",
	})
	for at, want := range map[string]string{"1.3.1.1.1.1.97": "text n/a", "1.3.1.1.1.1.99": "no instance",
		"1.3.1.1.1.1": "no instance", "1.3.1.1.2.1.97": "no instance"} {
		if got := say(view.Get(oid(t, at))); got != want {
			t.Errorf("%s: %s, want %s", at, got, want)
		}
	}
	if b, ok := view.Next(oid(t, "1.3.1.1.1.1.97.0")); !ok || short(b) != "1.3.1.1.1.1.98 text n/b" {
		t.Errorf("below a key: %s", short(b))
	}
}

// Another kind of thing takes the same package: these are a UPS's.
func TestOtherThing(t *testing.T) {
	view := compiled(t, `
apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.6.1.4.1.32473.1.2.1.0: {name: upsCharge, type: gauge, read: /feed/ups/charge, times: 100}
  1.3.6.1.4.1.32473.1.2.2.0: {name: upsOnBattery, type: integer, read: /feed/ups/onBattery, words: {true: 1, false: 2}}
  1.3.6.1.4.1.32473.1.2.3.0: {name: upsSecondsLeft, type: gauge, read: /feed/ups/bridges}
`).View(snmpview.Thing{Document: decoded(t, `{"feed": {"ups": {"charge": 0.875, "onBattery": true, "bridges": 412.3}}}`)})
	same(t, walk(t, view), []string{"e.2.1.0 gauge 88", "e.2.2.0 integer 1", "e.2.3.0 gauge 412"})
}

func TestNewChecks(t *testing.T) {
	if _, err := snmpview.New(&snmpfile.Table{}); !errors.Is(err, snmpfile.ErrInvalid) {
		t.Errorf("an empty table: %v", err)
	}
}
