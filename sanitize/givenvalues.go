// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"maps"
	"slices"

	"github.com/sineferro/roost/internal/rules"
)

// maxGivenID is the most bytes of a registry's Id that the documents of its values repeat, each of them.
const maxGivenID = 256

// givenValue is the current or the default value that a registry gives of an attribute: what a machine is set to, and no prose.
type givenValue struct {
	id, name string
	value    []byte
}

// doc is a Bios resource that holds the value alone, as the same attribute's, and where in it the value stands. What reads
// that resource so reads the registry's value in one way.
func (v givenValue) doc() (doc []byte, at int) {
	doc = appendQuoted([]byte(`{"@odata.type": "#Bios.v1_0_0.Bios", "AttributeRegistry": `), v.id)
	doc = append(appendQuoted(append(doc, `, "Attributes": {`...), v.name), ": "...)
	return append(append(slices.Clone(doc), v.value...), "}}"...), len(doc)
}

// givenValues are the values that a body gives of attributes as a registry does, by their offsets.
func givenValues(data []byte) map[int]givenValue {
	if !bytes.Contains(data, []byte(`"RegistryEntries"`)) {
		return nil
	}
	var id, at, name string
	var held []rules.Leaf // of the attribute at at
	type named struct {
		rules.Leaf
		name string
	}
	var all []named
	settle := func() {
		for _, l := range held {
			if name != "" {
				all = append(all, named{l, name})
			}
		}
		held, name = held[:0], ""
	}
	_ = eachJSONString(data, func(l rules.Leaf) error {
		n := l.Names
		if len(n) == 1 && n[0] == "Id" && !l.Name && !l.Number {
			id = rules.Unquote(data[l.Start:l.End])
		}
		if len(n) < 4 || n[0] != "RegistryEntries" || n[1] != "Attributes" || !l.Index[2] || l.Name {
			return nil
		}
		if n[2] != at {
			settle()
			at = n[2]
		}
		switch n[3] {
		case "AttributeName":
			if len(n) == 4 && !l.Number {
				name = rules.Unquote(data[l.Start:l.End])
			}
		case "CurrentValue", "DefaultValue":
			// A maker's default that is a word of settings names no machine, whatever its attribute's name.
			if n[3] == "DefaultValue" && !l.Number && rules.Setting(rules.Unquote(data[l.Start:l.End])) {
				return nil
			}
			held = append(held, rules.Leaf{Start: l.Start, End: l.End})
		}
		return nil
	})
	settle()
	if len(all) == 0 {
		return nil
	}
	if len(id) > maxGivenID {
		id = ""
	}
	out := make(map[int]givenValue, len(all))
	for _, v := range all {
		out[v.Start] = givenValue{id, v.name, data[v.Start:v.End]}
	}
	return out
}

// given collects what the values that body i, one JSON document, gives of attributes hold.
func (c *collector) given(i int, body []byte, set *rules.Set) error {
	values := givenValues(body)
	for _, at := range slices.Sorted(maps.Keys(values)) {
		doc, _ := values[at].doc()
		read, err := c.read(doc, set)
		if err != nil {
			return err
		}
		if b := c.of(i); len(read.placed)+len(read.passwords) > 0 {
			if b.given == nil {
				b.given = map[int]collected{}
			}
			b.given[at] = read
		}
	}
	return nil
}

// given is the value of an attribute, at at of document d and at path in it, swept.
func (p *plan) given(w *written, d docSweep, v givenValue, at int, path []string, index []bool) (string, error) {
	told := d.given[at]
	alone, only := v.doc()
	doc, _, err := p.sweepDoc(w, docSweep{set: d.set, file: d.file, depth: 1, outer: path, outerIndex: index,
		placed: told.placed, passwords: told.passwords, only: only, pairs: d.pairs}, alone)
	if err != nil {
		return "", err
	}
	out := ""
	err = eachJSONString(doc, func(l rules.Leaf) error {
		if len(l.Names) == 2 && !l.Name {
			if out = string(doc[l.Start:l.End]); !l.Number {
				out = rules.Unquote(doc[l.Start:l.End])
			}
		}
		return nil
	})
	return out, err
}

// given scans the value of an attribute, which stands at w.
func (j *jsonScan) given(w where, v givenValue) error {
	doc, at := v.doc()
	return (&jsonScan{s: j.s, file: j.file, set: j.set, cred: j.cred, body: true, trace: j.trace, bios: j.set != nil,
		only: &standIn{w, at}}).run(doc)
}

// standIn says that of a document one value alone is read, the one at at, which stands at w in the file.
type standIn struct {
	w  where
	at int
}
