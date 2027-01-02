// SPDX-License-Identifier: BSD-3-Clause

package snmpview

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
)

// The most parts that an OID may have.
const maxParts = 128

// Thing is what a view shows, at one instant.
type Thing struct {
	// Name is what {name} stands for.
	Name string
	// Document is the thing's JSON document as encoding/json decodes it into an any, with or without UseNumber. A value of
	// another Go type has no instance. It must not change while the view is used.
	Document any
	// UpTime is how long the thing has run.
	UpTime time.Duration
	// Cycle is how long the thing takes to power-cycle, which an act may wait.
	Cycle time.Duration
	// Operator does what a SET asks for. A table that writes nothing needs none.
	Operator Operator
}

// Table is a table of a roost, made ready to be looked through. It may be used by several at once.
type Table struct {
	// In the order of their OIDs, none within another.
	entries []entry
}

// An entry is an object that is there once, or a table of rows.
type entry struct {
	oid     snmp.OID
	one     *object
	each    []string
	columns []column
}

type column struct {
	number uint32
	object
}

// column is the place of the column with a number among an entry's, or of the first after it.
func (e entry) column(number uint32) (int, bool) {
	return slices.BinarySearchFunc(e.columns, number, func(c column, n uint32) int { return cmp.Compare(c.number, n) })
}

type object struct {
	snmpfile.Object
	// The steps of Read or Count.
	steps []string
}

// New makes a table ready. It refuses one that no agent could show, as snmpfile.Table.Check does, and keeps what it holds.
func New(t *snmpfile.Table) (*Table, error) {
	if err := t.Check(); err != nil {
		return nil, err
	}
	// Check has seen that every OID and column number reads.
	entries := make([]entry, 0, len(t.Objects)+len(t.Tables))
	for key, o := range t.Objects {
		at, _ := snmp.ParseOID(key)
		one := compiled(o)
		entries = append(entries, entry{oid: at, one: &one})
	}
	for key, r := range t.Tables {
		at, _ := snmp.ParseOID(key)
		e := entry{oid: at, each: steps(strings.TrimPrefix(r.Each, "/"))}
		for number, o := range r.Columns {
			n, _ := strconv.ParseUint(number, 10, 32)
			e.columns = append(e.columns, column{uint32(n), compiled(o)})
		}
		slices.SortFunc(e.columns, func(a, b column) int { return cmp.Compare(a.number, b.number) })
		entries = append(entries, e)
	}
	slices.SortFunc(entries, func(a, b entry) int { return a.oid.Compare(b.oid) })
	return &Table{entries}, nil
}

func compiled(o snmpfile.Object) object {
	out := object{Object: o}
	if pointer := o.Read + o.Count; pointer != "" {
		out.steps = steps(strings.TrimPrefix(pointer, "/"))
	}
	return out
}

// steps are those of a JSON pointer without its first /.
func steps(pointer string) []string {
	out := strings.Split(pointer, "/")
	for i, s := range out {
		out[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return out
}

// walk is what stands at the steps below v, and nil where nothing or null does.
func walk(v any, steps []string) any {
	for _, step := range steps {
		switch of := v.(type) {
		case map[string]any:
			v = of[step]
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 || i >= len(of) || strconv.Itoa(i) != step {
				return nil
			}
			v = of[i]
		default:
			return nil
		}
	}
	return v
}

// View is the thing through the table: what an agent shows while it answers one request.
func (t *Table) View(thing Thing) snmp.View {
	v := &view{entries: t.entries, thing: thing, rows: make([]rows, len(t.entries))}
	for i, e := range t.entries {
		if e.one == nil {
			v.rows[i] = rowsOf(thing.Document, e)
		}
	}
	return v
}

type view struct {
	entries []entry
	thing   Thing
	// By the place of their table among the entries.
	rows []rows
}

// rows are those of one table: a list's by their place, or an object's by their keys, in the order of their indexes.
type rows struct {
	list  []any
	keyed []keyed
}

type keyed struct {
	index snmp.OID
	key   string
	row   any
}

func rowsOf(document any, e entry) (r rows) {
	switch each := walk(document, e.each).(type) {
	case []any:
		r.list = each
	case map[string]any:
		// A text as an index is its length and then its bytes (RFC 2578, section 7.7), after the table, 1 and a column.
		most := maxParts - len(e.oid) - 3
		for _, key := range slices.Collect(maps.Keys(each)) {
			if len(key) > most {
				continue
			}
			index := append(make(snmp.OID, 0, len(key)+1), uint32(len(key))) //nolint:gosec // at most maxParts
			for _, b := range []byte(key) {
				index = append(index, uint32(b))
			}
			r.keyed = append(r.keyed, keyed{index, key, each[key]})
		}
		slices.SortFunc(r.keyed, func(a, b keyed) int { return a.index.Compare(b.index) })
	}
	return r
}

func (r rows) count() int { return len(r.list) + len(r.keyed) }

// at is the row at place i, what {index} stands for in it, and the parts that its OID ends with.
func (r rows) at(i int) (row any, key string, index snmp.OID) {
	if r.keyed != nil {
		k := r.keyed[i]
		return k.row, k.key, k.index
	}
	return r.list[i], strconv.Itoa(i + 1), snmp.OID{uint32(i + 1)} //nolint:gosec // a list of a document is no 4 Gi long
}

// find is the place of the row with this index.
func (r rows) find(index snmp.OID) (int, bool) {
	if r.keyed != nil {
		return slices.BinarySearchFunc(r.keyed, index, func(k keyed, index snmp.OID) int { return k.index.Compare(index) })
	}
	if len(index) != 1 || index[0] == 0 || uint64(index[0]) > uint64(len(r.list)) {
		return 0, false
	}
	return int(index[0]) - 1, true
}

// after is the place of the first row whose index comes after tail.
func (r rows) after(tail snmp.OID) int {
	if r.keyed != nil {
		i, found := r.find(tail)
		if found {
			i++
		}
		return i
	}
	if len(tail) == 0 {
		return 0
	}
	return min(int(tail[0]), len(r.list))
}

// last is the place of the last entry whose OID is not after o, or -1. Only that one can be o or hold it.
func (v *view) last(o snmp.OID) int {
	i, found := slices.BinarySearchFunc(v.entries, o, func(e entry, o snmp.OID) int { return e.oid.Compare(o) })
	if found {
		return i
	}
	return i - 1
}

func within(o, of snmp.OID) bool { return len(o) >= len(of) && o[:len(of)].Compare(of) == 0 }

// place is where a name leads: an object, and the instance of it if there is one.
type place struct {
	object *object
	there  bool
	// What the object reads from, and {index}.
	from any
	key  string
}

func (v *view) locate(o snmp.OID) place {
	i := v.last(o)
	if i >= 0 && within(o, v.entries[i].oid) {
		e := v.entries[i]
		switch rest := o[len(e.oid):]; {
		case e.one != nil && len(rest) == 0:
			return place{object: e.one, there: true, from: v.thing.Document}
		case e.one == nil && len(rest) >= 2 && rest[0] == 1:
			c, found := e.column(rest[1])
			if !found {
				break
			}
			p := place{object: &e.columns[c].object}
			if r, found := v.rows[i].find(rest[2:]); found {
				p.there = true
				p.from, p.key, _ = v.rows[i].at(r)
			}
			return p
		}
	}
	// An object that is there once has the OID of its instance, x.0: any other name at or below x is that object's, too.
	for _, j := range []int{i, i + 1} {
		if j >= 0 && j < len(v.entries) {
			if e := v.entries[j]; e.one != nil && e.oid[len(e.oid)-1] == 0 && within(o, e.oid[:len(e.oid)-1]) {
				return place{object: e.one}
			}
		}
	}
	return place{}
}

func (v *view) Get(o snmp.OID) snmp.Value {
	p := v.locate(o)
	if p.object == nil {
		return snmp.NoSuchObject
	}
	if p.there {
		if value, ok := v.value(p.object, p.from, p.key); ok {
			return value
		}
	}
	return snmp.NoSuchInstance
}

// Next searches for where after stands, and passes over only what has no instance.
func (v *view) Next(after snmp.OID) (snmp.Binding, bool) {
	i := v.last(after)
	if i < 0 || !within(after, v.entries[i].oid) {
		i++
	}
	for ; i < len(v.entries); i++ {
		e := v.entries[i]
		if e.one != nil {
			if e.oid.Compare(after) > 0 {
				if value, ok := v.value(e.one, v.thing.Document, ""); ok {
					return snmp.Binding{OID: slices.Clone(e.oid), Value: value}, true
				}
			}
			continue
		}
		var tail snmp.OID
		if within(after, e.oid) {
			tail = after[len(e.oid):]
		}
		// The first column and, in it, what the rows have to come after.
		c := 0
		var index snmp.OID
		if len(tail) > 0 && tail[0] > 1 {
			continue
		}
		if len(tail) > 1 && tail[0] == 1 {
			var found bool
			c, found = e.column(tail[1])
			if found {
				index = tail[2:]
			}
		}
		r := v.rows[i]
		for ; c < len(e.columns); c, index = c+1, nil {
			for at := r.after(index); at < r.count(); at++ {
				row, key, parts := r.at(at)
				if value, ok := v.value(&e.columns[c].object, row, key); ok {
					return snmp.Binding{OID: e.oid.Append(1, e.columns[c].number).Append(parts...), Value: value}, true
				}
			}
		}
	}
	return snmp.Binding{}, false
}
