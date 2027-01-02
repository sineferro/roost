// SPDX-License-Identifier: BSD-3-Clause

package snmpview

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
)

// Act is one call of a thing's operator.
type Act struct {
	// After is how long after the SET it is to be done, 0 for at once.
	After time.Duration
	// Do is the word of the act, and Body what it takes, a JSON object.
	Do   string
	Body json.RawMessage
}

// ErrNotWritable is what an Operator's Check returns, wrapped or not, for an act on what cannot be written.
var ErrNotWritable = errors.New("cannot be written")

// Operator is what does the acts of a SET.
type Operator interface {
	// Check says whether the acts could be done, all of them, and does none.
	Check([]Act) error
	// Do does all of the acts or none.
	Do([]Act) error
}

// Check makes one list of acts of all the bindings. A SET that the operator will not have is refused at the first binding that
// it will not have by itself: notWritable where it says ErrNotWritable, and else inconsistentValue.
func (v *view) Check(bindings []snmp.Binding) (func() error, error) {
	var all []Act
	each := make([][]Act, len(bindings))
	for i, b := range bindings {
		acts, status, err := v.acts(b)
		if err != nil {
			return nil, err
		}
		if status != 0 {
			return nil, &snmp.SetError{Status: status, Index: i}
		}
		each[i] = acts
		all = append(all, acts...)
	}
	if all == nil {
		return func() error { return nil }, nil
	}
	if err := v.thing.Operator.Check(all); err != nil {
		// If each passes by itself, it is the last that did not go with the others.
		at := slices.IndexFunc(each[:len(each)-1], func(acts []Act) bool { return v.thing.Operator.Check(acts) != nil })
		if at < 0 {
			at = len(each) - 1
		}
		status := snmp.StatusInconsistentValue
		if errors.Is(v.thing.Operator.Check(each[at]), ErrNotWritable) {
			status = snmp.StatusNotWritable
		}
		return nil, &snmp.SetError{Status: status, Index: at}
	}
	return func() error { return v.thing.Operator.Do(all) }, nil
}

// acts are those of one binding, or why it cannot be set, in the order of RFC 3416, section 4.2.5.
func (v *view) acts(b snmp.Binding) ([]Act, snmp.Status, error) {
	p := v.locate(b.OID)
	switch {
	case p.object == nil || p.object.Write == nil:
		return nil, snmp.StatusNotWritable, nil
	case b.Value.Kind() != snmp.KindInteger:
		return nil, snmp.StatusWrongType, nil
	}
	n := strconv.Itoa(int(b.Value.Int()))
	written, known := p.object.Write[n]
	if !known {
		return nil, snmp.StatusWrongValue, nil
	}
	if p.there {
		_, p.there = v.value(p.object, p.from, p.key)
	}
	if !p.there {
		return nil, snmp.StatusNoCreation, nil
	}
	fill := strings.NewReplacer("{name}", v.thing.Name, "{index}", p.key, "{value}", n)
	acts := make([]Act, len(written))
	for i, a := range written {
		body, err := json.Marshal(filled(a.Body, fill))
		if err != nil {
			return nil, 0, err
		}
		after := a.Delay()
		if a.After == snmpfile.AfterCycle {
			after = v.thing.Cycle
		}
		acts[i] = Act{after, a.Do, body}
	}
	return acts, 0, nil
}

// filled is a copy of a body with its texts filled in, and an object where a body is left out.
func filled(body any, fill *strings.Replacer) any {
	switch body := body.(type) {
	case string:
		return fill.Replace(body)
	case map[string]any:
		out := make(map[string]any, len(body))
		for key, of := range body {
			out[key] = filled(of, fill)
		}
		return out
	case []any:
		out := make([]any, len(body))
		for i, of := range body {
			out[i] = filled(of, fill)
		}
		return out
	}
	return body
}
