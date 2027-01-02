// SPDX-License-Identifier: BSD-3-Clause

package snmpfile

import (
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/yamlfile"
)

// ErrInvalid is a file that reads as YAML and describes no table there can be.
var ErrInvalid = errors.New("is not a valid SNMP table")

// MaxBytes is the most bytes a table's file may hold.
const MaxBytes = 64 << 10

// A body of an act lies ten deep: tables, a table, columns, a column, write, a number, its acts, an act and its body.
const maxDepth = 12

// The most parts of an OID, as SNMP has it, and of a table, below which come .1, a column and an index.
const maxParts, maxTableParts = 128, 120

// The most bytes of a text, the most acts of one number that is set, and the longest that one may wait.
const maxText, maxActs, maxAfter = 255, 8, time.Hour

// The types of an object.
var types = []string{"integer", "gauge", "counter", "counter64", "ticks", "text", "oid"}

// Table is the objects that a thing shows by SNMP. It is written as JSON with the names that its file has.
type Table struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
	From       string `yaml:"from" json:"from"`
	// Objects are the instances that are there once, by their OID.
	Objects map[string]Object `yaml:"objects" json:"objects,omitempty"`
	// Tables are by their OID. The instance of column c and index i of one is at OID.1.c.i.
	Tables map[string]Rows `yaml:"tables" json:"tables,omitempty"`
}

// Object is an instance, or a column. It shows one of Value, Read and Count.
type Object struct {
	Name string `yaml:"name" json:"name"`
	// Type is integer, gauge, counter, counter64, ticks, text or oid.
	Type string `yaml:"type" json:"type"`
	// Value is what is shown as it is written, where {name} is the thing's name, {index} the row and {uptime} the time
	// that the thing has run.
	Value string `yaml:"value" json:"value,omitempty"`
	// Read is a JSON pointer into the thing's document, and in a column one from the row, with no / in front.
	Read string `yaml:"read" json:"read,omitempty"`
	// Count is a pointer to a list or an object, whose number of members is shown.
	Count string `yaml:"count" json:"count,omitempty"`
	// Times is the factor from what is read to the integer that is shown, nil for 1.
	Times *float64 `yaml:"times" json:"times,omitempty"`
	// Words gives what is read, written as text, the integer that shows it. What is in no word has no instance.
	Words map[string]int32 `yaml:"words" json:"words,omitempty"`
	// Write is what is done when the object is set to a number, by that number. Without it the object is not writable.
	Write map[string][]Act `yaml:"write" json:"write,omitempty"`
}

// Rows are a table: a row for each member of what Each points to, by its index from 1 in a list and by its key in an object.
type Rows struct {
	Name    string            `yaml:"name" json:"name"`
	Each    string            `yaml:"each" json:"each"`
	Columns map[string]Object `yaml:"columns" json:"columns"`
}

// AfterCycle is the After of an act that is done once the thing's power cycle is over.
const AfterCycle = "{cycle}"

// Act is one act of the thing's operator, as its schedule takes them. In the texts of Body {name} is the thing's name, {index}
// the row and {value} the number that was set.
type Act struct {
	// After is how long after the request it is done, as 5s, or AfterCycle, and empty for at once.
	After string         `yaml:"after" json:"after,omitempty"`
	Do    string         `yaml:"do" json:"do"`
	Body  map[string]any `yaml:"body" json:"body,omitempty"`
}

// Delay is After as a time, of a table that was checked, and 0 for AfterCycle, which the table does not say.
func (a Act) Delay() time.Duration {
	d, _ := time.ParseDuration(a.After)
	return d
}

// Read reads a table.
func Read(data []byte, shared *yamlfile.Reader) (*Table, error) {
	t := &Table{}
	file := take.File{Bytes: MaxBytes, Depth: maxDepth, Invalid: ErrInvalid}
	if err := file.Read(data, shared, "SNMPTable", t, func(*take.Names) error { return t.Check() }); err != nil {
		return nil, err
	}
	return t, nil
}

type checker struct {
	*take.Names
	names map[string]bool
}

// Check refuses a table that no agent could show, as Read does. It is for a table that came from elsewhere than a file.
func (t *Table) Check() error {
	c := &checker{Names: take.NewNames(ErrInvalid, 0), names: map[string]bool{}}
	switch {
	case t.APIVersion != yamlfile.APIVersion || t.Kind != "SNMPTable":
		return c.Refuse("/apiVersion", "no "+yamlfile.APIVersion+" SNMPTable")
	case !slices.Contains(layoutfile.FromWords, t.From):
		return c.Refuse("/from", layoutfile.NoFrom)
	case len(t.Objects)+len(t.Tables) == 0:
		return c.Refuse("/objects", "no object and no table")
	}
	var all []placed
	for _, key := range slices.Sorted(maps.Keys(t.Objects)) {
		at := take.Under("/objects", key)
		parts := oid(key, maxParts)
		if parts == nil {
			return c.Refuse(at, "not an OID")
		}
		all = append(all, placed{parts, at})
		if err := c.object(at, t.Objects[key], false); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(t.Tables)) {
		at := take.Under("/tables", key)
		parts := oid(key, maxTableParts)
		if parts == nil {
			return c.Refuse(at, "not an OID")
		}
		all = append(all, placed{parts, at})
		if err := c.rows(at, t.Tables[key]); err != nil {
			return err
		}
	}
	// Sorted, what lies within another follows it.
	slices.SortStableFunc(all, func(a, b placed) int { return a.oid.Compare(b.oid) })
	for i := 1; i < len(all); i++ {
		if under := all[i-1].oid; len(all[i].oid) >= len(under) && all[i].oid[:len(under)].Compare(under) == 0 {
			return c.Refuse(all[i].at, "an OID that is another's, or within it")
		}
	}
	return nil
}

type placed struct {
	oid snmp.OID
	at  string
}

// oid is an OID in the one form that a file may have, or nil: as net/snmp writes it, with two parts at least and a root
// that a message can carry.
func oid(text string, most int) snmp.OID {
	o, err := snmp.ParseOID(text)
	if err != nil || o.String() != text || len(o) < 2 || len(o) > most || o[0] > 2 || o[0] < 2 && o[1] > 39 {
		return nil
	}
	return o
}

func (c *checker) name(at, name string) error {
	if !naming.Valid(name) || c.names[name] {
		return c.Refuse(at+"/name", "no name, or one that is there already")
	}
	c.names[name] = true
	return nil
}

func (c *checker) rows(at string, r Rows) error {
	if err := c.name(at, r.Name); err != nil {
		return err
	}
	if !pointer(r.Each, false) {
		return c.Refuse(at+"/each", "not a JSON pointer from the document's top")
	}
	if len(r.Columns) == 0 {
		return c.Refuse(at+"/columns", "none")
	}
	for _, key := range slices.Sorted(maps.Keys(r.Columns)) {
		at := take.Under(at+"/columns", key)
		if n, err := strconv.ParseUint(key, 10, 32); err != nil || n == 0 || strconv.FormatUint(n, 10) != key {
			return c.Refuse(at, "not a column's number, from 1")
		}
		if err := c.object(at, r.Columns[key], true); err != nil {
			return err
		}
	}
	return nil
}

// pointer says whether text is a JSON pointer with a step at least, from the top of the document, or from a row without the
// first /.
func pointer(text string, relative bool) bool {
	if !relative {
		var rooted bool
		if text, rooted = strings.CutPrefix(text, "/"); !rooted {
			return false
		}
	}
	if len(text) > maxText {
		return false
	}
	for step := range strings.SplitSeq(text, "/") {
		rest := strings.ReplaceAll(strings.ReplaceAll(step, "~0", ""), "~1", "")
		if step == "" || strings.Contains(rest, "~") {
			return false
		}
	}
	return true
}

// filled says whether every brace of text is of one of the placeholders.
func filled(text string, placeholders ...string) bool {
	for _, p := range placeholders {
		text = strings.ReplaceAll(text, "{"+p+"}", "")
	}
	return !strings.ContainsAny(text, "{}")
}

func (c *checker) object(at string, o Object, column bool) error {
	if err := c.name(at, o.Name); err != nil {
		return err
	}
	if !slices.Contains(types, o.Type) {
		return c.Refuse(at+"/type", "not a type of an object")
	}
	number := o.Type != "text" && o.Type != "oid"
	shows := 0
	for _, s := range []string{o.Value, o.Read, o.Count} {
		if s != "" {
			shows++
		}
	}
	switch {
	case shows != 1:
		return c.Refuse(at, "it has one of value, read and count")
	case o.Value != "" && !value(o.Type, o.Value, column):
		return c.Refuse(at+"/value", "no value of its type")
	case o.Read != "" && !pointer(o.Read, column):
		return c.Refuse(at+"/read", "not a JSON pointer: from the top in objects, and from the row, with no /, in a column")
	case o.Count != "" && (o.Type != "integer" && o.Type != "gauge" || !pointer(o.Count, column)):
		return c.Refuse(at+"/count", "a pointer, of an integer or a gauge")
	case o.Times != nil && (o.Read == "" || !number || !(*o.Times > 0 && *o.Times <= math.MaxUint32)):
		return c.Refuse(at+"/times", "a factor above 0 of a number that is read")
	case o.Words != nil && (o.Read == "" || o.Type != "integer" || o.Times != nil || len(o.Words) == 0):
		return c.Refuse(at+"/words", "words of an integer that is read, without times")
	case slices.ContainsFunc([]string{"True", "TRUE", "False", "FALSE"}, func(w string) bool { _, ok := o.Words[w]; return ok }):
		return c.Refuse(at+"/words", "true and false are written small")
	case o.Write != nil && (o.Type != "integer" || len(o.Write) == 0):
		return c.Refuse(at+"/write", "acts by the number that an integer is set to")
	}
	return c.writes(at+"/write", o.Write, column)
}

// value says whether text is what an object of a type may show as it is.
func value(of, text string, column bool) bool {
	if len(text) > maxText {
		return false
	}
	index := []string{"name"}
	if column {
		index = append(index, "index")
	}
	var err error
	switch of {
	case "text":
		return filled(text, index...)
	case "oid":
		return oid(text, maxParts) != nil
	}
	if of == "ticks" && text == "{uptime}" || column && text == "{index}" && (of == "integer" || of == "gauge") {
		return true
	}
	switch of {
	case "integer":
		_, err = strconv.ParseInt(text, 10, 32)
	case "counter64":
		_, err = strconv.ParseUint(text, 10, 64)
	default:
		_, err = strconv.ParseUint(text, 10, 32)
	}
	return err == nil
}

func (c *checker) writes(at string, write map[string][]Act, column bool) error {
	placeholders := []string{"name", "value"}
	if column {
		placeholders = append(placeholders, "index")
	}
	for _, key := range slices.Sorted(maps.Keys(write)) {
		at := take.Under(at, key)
		if n, err := strconv.ParseInt(key, 10, 32); err != nil || strconv.FormatInt(n, 10) != key {
			return c.Refuse(at, "not a number that an integer may be set to")
		}
		acts := write[key]
		if len(acts) == 0 || len(acts) > maxActs {
			return c.Refuse(at, "1 to 8 acts")
		}
		for i, a := range acts {
			at := at + "/" + strconv.Itoa(i)
			d, err := time.ParseDuration(a.After)
			switch {
			case !naming.Valid(a.Do):
				return c.Refuse(at+"/do", "not the word of an act")
			case a.After != "" && a.After != AfterCycle && (err != nil || d <= 0 || d > maxAfter):
				return c.Refuse(at+"/after", "a time above 0 and at most 1h, as 5s, or "+AfterCycle)
			case !bodied(a.Body, placeholders):
				return c.Refuse(at+"/body", "a text with another placeholder than the place has, or a number that is none")
			}
		}
	}
	return nil
}

// bodied says whether all of a body can be filled in and written as JSON.
func bodied(v any, placeholders []string) bool {
	switch v := v.(type) {
	case string:
		return filled(v, placeholders...)
	case float64:
		return !math.IsNaN(v) && !math.IsInf(v, 0)
	case map[string]any:
		for key, of := range v {
			if !filled(key) || !bodied(of, placeholders) {
				return false
			}
		}
	case []any:
		for _, of := range v {
			if !bodied(of, placeholders) {
				return false
			}
		}
	case nil, bool, int, int64, uint64:
	default:
		return false
	}
	return true
}

// Notices are what a table that was checked may have and is probably a mistake.
func (t *Table) Notices() (notices []string) {
	keys := slices.Sorted(maps.Keys(t.Objects))
	// The cells of one row that are written out differ in their column alone, right below the entry, which is .1.
	row := func(key string) string {
		p := strings.Split(key, ".")
		if n := len(p); n > 3 && p[n-3] == "1" {
			return strings.Join(p[:n-2], ".") + " " + p[n-1]
		}
		return ""
	}
	columns := map[string]int{}
	for _, key := range keys {
		columns[row(key)]++
	}
	for _, key := range keys {
		if r := row(key); !strings.HasSuffix(key, ".0") && (r == "" || columns[r] < 2) {
			at := take.Under("/objects", key)
			notices = append(notices, at+": the OID does not end in .0, as that of an object there once does")
		}
	}
	return notices
}
