// SPDX-License-Identifier: BSD-3-Clause

package yamlfile

import (
	"cmp"
	"encoding"
	"errors"
	"iter"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
)

var (
	selfRead     = reflect.TypeFor[yaml.Unmarshaler]()
	textRead     = reflect.TypeFor[encoding.TextUnmarshaler]()
	nodeType     = reflect.TypeFor[yaml.Node]()
	durationType = reflect.TypeFor[time.Duration]()
)

// Lined is err, a refusal by its place of the file that data holds, with the line of that place, or of the nearest thing
// above it that the file writes. Any other err is as it was. It parses data again, so it is for a file that is refused.
func Lined(err error, data []byte) error {
	e, ok := errors.AsType[*fault.Error](err)
	if !ok || e.Line > 0 || e.At == "" {
		return err
	}
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil {
		return err
	}
	line := *e
	line.Line = lineOf(&doc, e.At)
	return &line
}

// Refused is err as the refusal of the file that data holds, for a loader whose own kind of refusal is kind: a number and a
// null that a file may not hold there are of that kind, and a place has its line, as Lined gives it.
func Refused(kind, err error, data []byte) error {
	if errors.Is(err, ErrNumber) || errors.Is(err, ErrNull) {
		err = fault.As(kind, err)
	}
	return Lined(err, data)
}

// lineOf is the line of the key or the item at at, or of the nearest above it that is there.
func lineOf(doc *yaml.Node, at string) int {
	n, line := Below(doc), 0
	for _, step := range strings.Split(at, "/")[1:] {
		var next *yaml.Node
		if n.Kind == yaml.SequenceNode {
			if i, err := strconv.Atoi(step); err == nil && i >= 0 && i < len(n.Content) {
				next, line = n.Content[i], n.Content[i].Line
			}
		} else {
			for k, v := range Pairs(n) {
				if fault.Key(k.Value) == step {
					next, line = v, k.Line
				}
			}
		}
		if next == nil {
			break
		}
		n = next
	}
	return line
}

// placed refuses the node n of doc as kind, at its line and its place.
func placed(kind error, doc, n *yaml.Node, why string) error {
	at, _ := placeOf(doc, n)
	return &fault.Error{Kind: kind, Line: n.Line, At: at, Why: why}
}

// placeOf is the place of n, a value or a key, below in.
func placeOf(in, n *yaml.Node) (at string, ok bool) {
	if in == n {
		return "", true
	}
	if in.Kind == yaml.MappingNode {
		for k, v := range Pairs(in) {
			at, ok := placeOf(v, n)
			if ok || k == n {
				return "/" + fault.Key(k.Value) + at, true
			}
		}
		return "", false
	}
	for i, c := range in.Content {
		if at, ok := placeOf(c, n); ok {
			if in.Kind == yaml.SequenceNode {
				at = "/" + strconv.Itoa(i) + at
			}
			return at, true
		}
	}
	return "", false
}

var parserSays = regexp.MustCompile(`^yaml: (?:line ([0-9]+): )?(.*)$`)

// syntax refuses data, which the parser did not read for err, at the line where it stopped. The parser names the line of what
// it could not go on with only where that is one of its tokens: for a block whose next line does not fit, it names the line
// before the block, and for a fault in the characters none.
func syntax(data []byte, err error) error {
	said := parserSays.FindStringSubmatch(err.Error())
	if said == nil {
		return ErrSyntax
	}
	line, _ := strconv.Atoi(said[1])
	why := said[2]
	if line == 0 || strings.HasPrefix(why, "did not find expected") {
		line = cmp.Or(stopped(data, err.Error()), line)
	}
	if strings.HasPrefix(why, "unknown anchor") {
		why = "an alias of no anchor"
	}
	return &fault.Error{Kind: ErrSyntax, Line: line, Why: why}
}

// stopped is the least number of the lines of data that the parser refuses as it refuses all of them.
func stopped(data []byte, as string) int {
	var ends []int
	for i, c := range data {
		if c == '\n' || i == len(data)-1 {
			ends = append(ends, i+1)
		}
	}
	i := sort.Search(len(ends), func(i int) bool {
		err := yaml.Unmarshal(data[:ends[i]], new(yaml.Node))
		return err != nil && err.Error() == as
	})
	if i == len(ends) {
		return 0
	}
	return i + 1
}

// refusal is what the decoder's err is refused as, nil for none: doc, which a t was read from, at the first place that a t
// is not read from.
func refusal(err error, t reflect.Type, doc *yaml.Node) error {
	if err == nil {
		return nil
	}
	if e := misread(t, Below(doc), ""); e != nil {
		return e
	}
	return ErrType
}

// misread is the refusal of the first place at or below n, at at, that a t is not read from, nil where there is none.
func misread(t reflect.Type, n *yaml.Node, at string) *fault.Error {
	t = pointed(t)
	if !readsItself(t) {
		if key, known := unknown(t, n); key != nil {
			return &fault.Error{Kind: ErrUnknownField, Line: key.Line, At: at + "/" + fault.Key(key.Value),
				Why: "the keys here are " + strings.Join(known, ", ") + "; a later release may read more"}
		}
		var found *fault.Error
		if Parts(t, n, at, func(t reflect.Type, c *yaml.Node, at string) bool {
			if c != n { // what is inline has its keys among those of the struct it is in
				found = misread(t, c, at)
			}
			return found == nil
		}) {
			return found
		}
	}
	err := n.Decode(reflect.New(t).Interface())
	if err == nil {
		return nil
	}
	var te *yaml.TypeError
	why := expected(t, n)
	if !errors.As(err, &te) && !errors.Is(err, ErrType) {
		why = err.Error() // the type's own, in fixed words
	}
	return &fault.Error{Kind: ErrType, Line: n.Line, At: at, Why: why}
}

func pointed(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// readsItself says whether a t is read from its node by no field, item or value of its own.
func readsItself(t reflect.Type) bool {
	p := reflect.PointerTo(t)
	return p.Implements(selfRead) || p.Implements(textRead) || t == nodeType || t.Kind() == reflect.Interface
}

// unknown is the first key of n that a t has no field for, and the keys that it has.
func unknown(t reflect.Type, n *yaml.Node) (key *yaml.Node, known []string) {
	if t.Kind() != reflect.Struct || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	fields := map[string]bool{}
	for key := range keys(t) {
		fields[key] = true
	}
	for k := range Pairs(n) {
		if !fields[k.Value] {
			return k, slices.Sorted(maps.Keys(fields))
		}
	}
	return nil, nil
}

// keys are the keys that a mapping a struct t is read from may have, those of its inline fields among them, each with the
// type it is read as.
func keys(t reflect.Type) iter.Seq2[string, reflect.Type] {
	return func(yield func(string, reflect.Type) bool) {
		for f := range t.Fields() {
			key, inline, ok := keyOf(f)
			if !ok {
				continue
			}
			if !inline {
				if !yield(key, f.Type) {
					return
				}
				continue
			}
			for key, t := range keys(f.Type) {
				if !yield(key, t) {
					return
				}
			}
		}
	}
}

// keyOf is the key that the field f is read from, or whether its own fields are inline; not ok for one that is not read.
func keyOf(f reflect.StructField) (key string, inline, ok bool) {
	key, options, _ := strings.Cut(f.Tag.Get("yaml"), ",")
	return cmp.Or(key, strings.ToLower(f.Name)), slices.Contains(strings.Split(options, ","), "inline"),
		f.IsExported() && key != "-"
}

// expected says what a t is read from, and what n is in place of it.
func expected(t reflect.Type, n *yaml.Node) string {
	want := "another value"
	switch kind := t.Kind(); {
	case t == durationType, t == reflect.TypeFor[Duration]():
		want = "a length of time as 31s, 5m or 1h"
	case kind == reflect.String:
		want = "a text"
	case kind == reflect.Bool:
		want = "true or false"
	case kind == reflect.Float32, kind == reflect.Float64:
		want = "a number"
	case kind == reflect.Slice, kind == reflect.Array:
		want = "a list"
	case kind == reflect.Struct, kind == reflect.Map:
		want = "a mapping of keys to values"
	case t.ConvertibleTo(reflect.TypeFor[int]()):
		if whole := strings.Trim(n.Value, "-0123456789") == ""; n.ShortTag() == "!!int" || n.ShortTag() == "!!float" && whole {
			return "a number past what this key takes"
		}
		want = "a whole number"
	}
	return found(n) + ", where " + want + " is read"
}

// found says what n is.
func found(n *yaml.Node) string {
	switch n.Kind {
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	}
	switch n.ShortTag() {
	case "!!null":
		return "a null"
	case "!!bool":
		return "true or false"
	case "!!int", "!!float":
		return "a number"
	}
	return "a text"
}

// ErrNull is a null, or a value left empty, where one would read as if nothing were there.
var ErrNull = errors.New("a null, which would read as left out")

// NoNull refuses the first null at or below n, at at, with ErrNull. n may be nil, for what is not there.
func NoNull(n *yaml.Node, at string) error {
	if n == nil {
		return nil
	}
	var first func(n *yaml.Node) *yaml.Node
	first = func(n *yaml.Node) *yaml.Node {
		if IsNull(n) {
			return n
		}
		for _, c := range n.Content {
			if null := first(c); null != nil {
				return null
			}
		}
		return nil
	}
	null := first(n)
	if null == nil {
		return nil
	}
	return fault.Below(placed(ErrNull, n, null, ""), at)
}

// IsNull says whether n is there and is a null.
func IsNull(n *yaml.Node) bool { return n != nil && n.ShortTag() == "!!null" }

// Nulls refuses a null item of a list, which the decoder drops, so that those after it take its place, and a null value of a
// map, which it reads as one that states nothing, wherever a t is read from n. A value of no fields has nothing to state, what
// takes any value takes a null, and a value of a map that reads itself has its zero stand for one, which its own checks judge.
func Nulls(t reflect.Type, n *yaml.Node, at string) error {
	if t = pointed(t); readsItself(t) {
		return nil
	}
	of := t.Kind()
	var err error
	Parts(t, n, at, func(t reflect.Type, c *yaml.Node, at string) bool {
		held := of == reflect.Slice || of == reflect.Map
		t = pointed(t)
		any := t == nodeType || t.Kind() == reflect.Interface || t.Kind() == reflect.Struct && t.NumField() == 0 ||
			of == reflect.Map && readsItself(t)
		if held && IsNull(c) && !any {
			err = &fault.Error{Kind: ErrNull, Line: c.Line, At: at}
		} else {
			err = Nulls(t, c, at)
		}
		return err == nil
	})
	return err
}

// ErrNumber is a number that Whole reads as none.
var ErrNumber = errors.New("a number that is neither decimal digits nor 0x and hexadecimal digits")

// Numbers refuses a node n at at, which a t is to be read from, with ErrNumber and the place, where a number that t holds as a
// whole number is not written as Whole has it, after a minus sign where the type is a signed one of a stated size, as only
// those hold what may be below zero. A t of a single value that reads its node itself is held to that for a number of any
// kind; one of many values reads them as it will, and is left. A type of fractions also takes a point and an exponent. A
// duration is left, and so is what is read from a text. n may be a document, whose one value is read.
func Numbers(t reflect.Type, n *yaml.Node, at string) error {
	t = pointed(t)
	if n.Kind == yaml.DocumentNode && len(n.Content) == 1 {
		n = n.Content[0]
	}
	self := reflect.PointerTo(t).Implements(selfRead)
	switch {
	case reflect.PointerTo(t).Implements(textRead), t == durationType:
		return nil
	case self && (t.Kind() == reflect.Struct || t.Kind() == reflect.Slice || t.Kind() == reflect.Map):
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		own, signed, parts := self, false, false
		switch t.Kind() {
		case reflect.Float32, reflect.Float64:
			own, signed, parts = true, true, true
		case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			own, signed = true, true
		case reflect.Int, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			own = true
		}
		if !own || n.ShortTag() != "!!int" && n.ShortTag() != "!!float" {
			return nil
		}
		digits := *n
		digits.Value = strings.TrimPrefix(n.Value, "-")
		_, ok := Whole(&digits)
		ok = ok || parts && n.ShortTag() == "!!float" && decimals.MatchString(digits.Value)
		if !ok || !signed && digits.Value != n.Value {
			return &fault.Error{Kind: ErrNumber, Line: n.Line, At: at}
		}
		return nil
	}
	var err error
	Parts(t, n, at, func(t reflect.Type, n *yaml.Node, at string) bool {
		err = Numbers(t, n, at)
		return err == nil
	})
	return err
}

// cut refuses a number that is written as a fraction, 4.0 too, or that no integer of 64 bits holds, where a t that is read from
// n holds a whole one: the decoder drops what is after the point, and reads one just past the greatest as another number. n may
// be a document, whose one value is read.
func cut(t reflect.Type, n *yaml.Node) error {
	// Most trees hold no fraction, and the place of every node costs more than a look.
	if !fraction(n) {
		return nil
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) == 1 {
		n = n.Content[0]
	}
	var err error
	var look func(t reflect.Type, n *yaml.Node, at string) bool
	look = func(t reflect.Type, n *yaml.Node, at string) bool {
		if t = pointed(t); readsItself(t) {
			return true
		}
		if t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64 && n.Kind == yaml.ScalarNode && fraction(n) {
			err = &fault.Error{Kind: ErrType, Line: n.Line, At: at, Why: expected(t, n)}
		}
		Parts(t, n, at, look)
		return err == nil
	}
	look(t, n, "")
	return err
}

// fraction says whether a number at or below n is written as one, with a point or an exponent, or is a whole one past 64 bits,
// which has the same tag.
func fraction(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!float" && (strings.ContainsAny(n.Value, ".eE") || past(n.Value)) ||
		slices.ContainsFunc(n.Content, fraction)
}

// past says whether the decimal digits v, after a sign or none, are of a number that neither integer of 64 bits holds.
func past(v string) bool {
	_, signed := strconv.ParseInt(v, 10, 64)
	_, unsigned := strconv.ParseUint(v, 10, 64)
	return errors.Is(signed, strconv.ErrRange) && unsigned != nil
}

// Parts gives f each node right below n, which a t is to be read from, with the type it is read as and its place under at,
// until f says false: a list's items, a map's values, and what a struct has a field for, the fields inline in it as n itself.
// It says whether n is what holds such parts of a t.
func Parts(t reflect.Type, n *yaml.Node, at string, f func(t reflect.Type, n *yaml.Node, at string) bool) bool {
	switch {
	case t.Kind() == reflect.Slice && n.Kind == yaml.SequenceNode:
		for i, c := range n.Content {
			if !f(t.Elem(), c, at+"/"+strconv.Itoa(i)) {
				return true
			}
		}
	case t.Kind() == reflect.Map && n.Kind == yaml.MappingNode:
		for k, v := range Pairs(n) {
			if !f(t.Elem(), v, at+"/"+fault.Key(k.Value)) {
				return true
			}
		}
	case t.Kind() == reflect.Struct && n.Kind == yaml.MappingNode:
		for field := range t.Fields() {
			key, inline, ok := keyOf(field)
			if !ok {
				continue
			}
			v, place := n, at
			if !inline {
				v, place = Below(n, key), at+"/"+key
			}
			if v != nil && !f(field.Type, v, place) {
				return true
			}
		}
	default:
		return false
	}
	return true
}
