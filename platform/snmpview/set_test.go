// SPDX-License-Identifier: BSD-3-Clause

package snmpview_test

import (
	"cmp"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/platform/snmpview"
)

var errRefused = errors.New("no")

// operator writes down what it is given. It refuses an act whose body is refuse.
type operator struct {
	refuse  string
	why     error // of a refusal, errRefused where nil
	fails   error
	checked int
	done    []string
}

func said(acts []snmpview.Act) (out []string) {
	for _, a := range acts {
		out = append(out, fmt.Sprintf("%s %s %s", a.After, a.Do, a.Body))
	}
	return out
}

func (o *operator) Check(acts []snmpview.Act) error {
	o.checked++
	for _, a := range acts {
		if string(a.Body) == o.refuse {
			return cmp.Or(o.why, errRefused)
		}
	}
	return nil
}

func (o *operator) Do(acts []snmpview.Act) error {
	o.done = append(o.done, said(acts)...)
	return o.fails
}

func operated(t *testing.T, o *operator) snmp.View {
	t.Helper()
	return compiled(t, stripYAML(t)).View(snmpview.Thing{Name: "r1-a", Document: decoded(t, stripDocument), Operator: o,
		Cycle: 7 * time.Second})
}

func set(t *testing.T, at string, v snmp.Value) snmp.Binding {
	t.Helper()
	return snmp.Binding{OID: oid(t, at), Value: v}
}

func TestSet(t *testing.T) {
	o := &operator{}
	commit, err := operated(t, o).Check([]snmp.Binding{
		set(t, "e.1.3.1.6.2", snmp.Integer(3)), set(t, "e.1.2.1.6.1", snmp.Integer(1)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.checked != 1 || o.done != nil {
		t.Fatalf("checked %d times, done %v, before the commit", o.checked, o.done)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	same(t, o.done, []string{
		`0s feed-off {"of":"r1-a/2"}`, `7s feed-on {"of":"r1-a/2"}`, `0s breaker-close {"of":"r1-a/bank1"}`,
	})
}

func TestSetBodies(t *testing.T) {
	o := &operator{}
	view := compiled(t, `
apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.1.0:
    name: a
    type: integer
    read: /a
    write:
      -4:
        - do: plain
        - {do: nested, body: {of: ["{name}", {to: "{value}"}], n: 2.5, m: 3, b: true}}
`).View(snmpview.Thing{Name: `a"{value}`, Document: decoded(t, `{"a": 1}`), Operator: o})
	commit, err := view.Check([]snmp.Binding{set(t, "1.3.1.0", snmp.Integer(-4))})
	if err != nil {
		t.Fatal(err)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	same(t, o.done, []string{"0s plain {}", `0s nested {"b":true,"m":3,"n":2.5,"of":["a\"{value}",{"to":"-4"}]}`})
}

func TestSetRefused(t *testing.T) {
	good := set(t, "e.1.3.1.6.1", snmp.Integer(2))
	for name, c := range map[string]struct {
		at     string
		value  snmp.Value
		status snmp.Status
	}{
		"an object that is read only": {"1.3.6.1.2.1.1.5.0", snmp.Text("x"), snmp.StatusNotWritable},
		"a column that is read only":  {"e.1.3.1.3.1", snmp.Integer(1), snmp.StatusNotWritable},
		"no object":                   {"e.9.0", snmp.Integer(1), snmp.StatusNotWritable},
		"no column":                   {"e.1.3.1.9.1", snmp.Integer(1), snmp.StatusNotWritable},
		"a text":                      {"e.1.3.1.6.1", snmp.Text("2"), snmp.StatusWrongType},
		"a gauge":                     {"e.1.3.1.6.1", snmp.Gauge(2), snmp.StatusWrongType},
		"a number of no act":          {"e.1.3.1.6.1", snmp.Integer(4), snmp.StatusWrongValue},
		"a number of another column":  {"e.1.2.1.6.1", snmp.Integer(2), snmp.StatusWrongValue},
		"no row":                      {"e.1.3.1.6.4", snmp.Integer(2), snmp.StatusNoCreation},
		"no member":                   {"e.1.2.1.6.2", snmp.Integer(1), snmp.StatusNoCreation},
		"a column alone":              {"e.1.3.1.6", snmp.Integer(2), snmp.StatusNoCreation},
	} {
		t.Run(name, func(t *testing.T) {
			o := &operator{}
			commit, err := operated(t, o).Check([]snmp.Binding{good, set(t, c.at, c.value)})
			var refused *snmp.SetError
			if !errors.As(err, &refused) || refused.Status != c.status || refused.Index != 1 || commit != nil {
				t.Errorf("%v, want status %d at 1", err, c.status)
			}
			if o.checked != 0 || o.done != nil {
				t.Errorf("the operator was asked %d times and did %v", o.checked, o.done)
			}
		})
	}
}

// What the operator will not do is refused at the binding that it will not do by itself.
func TestSetOperatorRefuses(t *testing.T) {
	for why, status := range map[error]snmp.Status{
		errRefused: snmp.StatusInconsistentValue,
		fmt.Errorf("outlet 1: %w", snmpview.ErrNotWritable): snmp.StatusNotWritable,
	} {
		for at, bindings := range [][]snmp.Binding{
			{set(t, "e.1.3.1.6.1", snmp.Integer(2))},
			{set(t, "e.1.3.1.6.2", snmp.Integer(2)), set(t, "e.1.3.1.6.1", snmp.Integer(2))},
		} {
			o := &operator{refuse: `{"of":"r1-a/1"}`, why: why}
			commit, err := operated(t, o).Check(bindings)
			var refused *snmp.SetError
			if !errors.As(err, &refused) || refused.Status != status || refused.Index != at || commit != nil {
				t.Errorf("%v: %v, want status %d at %d", why, err, status, at)
			}
			if o.done != nil {
				t.Errorf("done: %v", o.done)
			}
		}
	}
}

func TestSetFails(t *testing.T) {
	commit, err := operated(t, &operator{fails: errRefused}).Check([]snmp.Binding{set(t, "e.1.3.1.6.1", snmp.Integer(2))})
	if err != nil {
		t.Fatal(err)
	}
	if err := commit(); !errors.Is(err, errRefused) {
		t.Errorf("commit: %v", err)
	}
}

func TestSetNothing(t *testing.T) {
	o := &operator{}
	commit, err := operated(t, o).Check(nil)
	if err != nil || commit() != nil || o.checked != 0 || o.done != nil {
		t.Errorf("%v, checked %d, done %v", err, o.checked, o.done)
	}
}
