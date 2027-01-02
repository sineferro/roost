// SPDX-License-Identifier: BSD-3-Clause

package snmpview_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/platform/snmpview"
)

// FuzzView takes any table that reads and any document: a walk goes forward and ends, Get says what Next said, and every
// instance, and any name, may be asked for and set.
func FuzzView(f *testing.F) {
	f.Add([]byte(stripYAML(f)), []byte(stripDocument), "1.3.6.1.4.1.32473.1.3.1.6.1", int32(2))
	f.Add([]byte(probe), []byte(`{"a": {"b": 1e99, "c": "up", "e": "1.3", "f": {"k": {"x": {"y": 1}}}}}`), "1.3.8.1.1", int32(1))
	f.Fuzz(func(t *testing.T, yaml, document []byte, name string, number int32) {
		read, err := snmpfile.Read(yaml, nil)
		var doc any
		in := json.NewDecoder(bytes.NewReader(document))
		if number%2 != 0 {
			in.UseNumber()
		}
		if err != nil || len(document) > 1<<12 || in.Decode(&doc) != nil {
			return
		}
		table, err := snmpview.New(read)
		if err != nil {
			t.Fatalf("a table that was read is refused: %v", err)
		}
		o := &operator{}
		view := table.View(snmpview.Thing{Name: "n", Document: doc, Operator: o})
		try := func(at snmp.OID) {
			view.Get(at)
			view.Next(at)
			commit, err := view.Check([]snmp.Binding{{OID: at, Value: snmp.Integer(number)}})
			if (err == nil) != (commit != nil) {
				t.Fatalf("%s: a commit and an error, or neither: %v", at, err)
			}
			if err == nil {
				if err := commit(); err != nil {
					t.Fatal(err)
				}
			}
		}
		if at, err := snmp.ParseOID(name); err == nil {
			try(at)
		}
		var at snmp.OID
		for range 200 {
			b, ok := view.Next(at)
			if !ok {
				return
			}
			if b.OID.Compare(at) <= 0 || len(b.OID) > 128 || say(view.Get(b.OID)) != say(b.Value) {
				t.Fatalf("after %s: %s", at, b.OID)
			}
			at = b.OID
			try(at)
		}
	})
}
