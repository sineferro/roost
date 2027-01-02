// SPDX-License-Identifier: BSD-3-Clause

package snmpview

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
)

// value is what an object shows of from, which is the document or a row, and false if it has no instance there.
func (v *view) value(o *object, from any, key string) (snmp.Value, bool) {
	readHook()
	if o.Value != "" {
		return v.written(o, key)
	}
	// What is not there fits no type below.
	x := walk(from, o.steps)
	if o.Count != "" {
		switch of := x.(type) {
		case []any:
			return number(o.Type, float64(len(of)), nil)
		case map[string]any:
			return number(o.Type, float64(len(of)), nil)
		}
		return snmp.Value{}, false
	}
	if o.Words != nil {
		word, ok := word(x)
		n, known := o.Words[word]
		return snmp.Integer(n), ok && known
	}
	switch text, isText := x.(string); o.Type {
	case "text":
		return snmp.Text(text), isText
	case "oid":
		return objectID(text)
	}
	return number(o.Type, x, o.Times)
}

// written is the value of an object that the table writes out.
func (v *view) written(o *object, key string) (snmp.Value, bool) {
	switch {
	case o.Type == "text":
		return snmp.Text(strings.NewReplacer("{name}", v.thing.Name, "{index}", key).Replace(o.Value)), true
	case o.Type == "oid":
		return objectID(o.Value)
	case o.Value == "{uptime}":
		// TimeTicks wrap, where another number of SNMP that is out of range shows its end.
		ticks := max(v.thing.UpTime/(10*time.Millisecond), 0)
		return number(o.Type, float64(ticks%(1<<32)), nil)
	case o.Value == "{index}":
		// A row that goes by a key has a number only if the key is one.
		n, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return snmp.Value{}, false
		}
		return number(o.Type, float64(n), nil)
	}
	return number(o.Type, json.Number(o.Value), nil)
}

// word is what a value is as the text that a table has words for.
func word(x any) (string, bool) {
	switch x := x.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case json.Number:
		return x.String(), true
	}
	return "", false
}

// objectID is a text as an OID, if a message can carry it.
func objectID(text string) (snmp.Value, bool) {
	o, err := snmp.ParseOID(text)
	if err != nil || len(o) < 2 || o[0] > 2 || o[0] < 2 && o[1] > 39 {
		return snmp.Value{}, false
	}
	return snmp.ObjectID(o), true
}

// number is x, times the factor and rounded to the nearest, as a number of a type. What is out of the type's range shows its
// end.
func number(of string, x any, times *float64) (snmp.Value, bool) {
	var f float64
	switch x := x.(type) {
	case float64:
		f = x
	case json.Number:
		// A float64 does not hold every counter of 64 bits.
		if n, err := strconv.ParseUint(string(x), 10, 64); err == nil && of == "counter64" && times == nil {
			return snmp.Counter64(n), true
		}
		var err error
		// Out of a float64's range is an infinity, which has an end too.
		if f, err = x.Float64(); err != nil && !math.IsInf(f, 0) {
			return snmp.Value{}, false
		}
	default:
		return snmp.Value{}, false
	}
	if times != nil {
		f *= *times
	}
	if math.IsNaN(f) {
		return snmp.Value{}, false
	}
	f = math.Round(f)
	natural := uint32(min(max(f, 0), math.MaxUint32))
	switch of {
	case "integer":
		return snmp.Integer(int32(min(max(f, math.MinInt32), math.MaxInt32))), true
	case "gauge":
		return snmp.Gauge(natural), true
	case "counter":
		return snmp.Counter(natural), true
	case "ticks":
		return snmp.Ticks(natural), true
	}
	if f >= 1<<64 {
		return snmp.Counter64(math.MaxUint64), true
	}
	return snmp.Counter64(uint64(max(f, 0))), true
}
