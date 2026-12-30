// SPDX-License-Identifier: BSD-3-Clause

// Package binding is the grammar of a stated row, which binds a place of a capture to a value of the machine: the place, the
// source, and the words for how the value is written. The platform's reader refuses a row by it, and a node expands one by it.
package binding

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/roost/platform/statekey"
)

// Why a row is refused. Neither quotes it.
var (
	ErrRow      = errors.New("is not in the row grammar")
	ErrTooLarge = errors.New("is over the bound")
)

// MaxText is the most bytes of a row's place and of its source, as written and as expanded. A place has at most maxHoles holes.
const (
	MaxText  = 1 << 10
	maxHoles = 8
)

// The prefixes of a source that shows a component's presence, and of one that shows a quantity.
const (
	PartPrefix     = "c:"
	QuantityPrefix = "q:"
)

// Form is how a row writes its value.
type Form string

const (
	AsCaptured Form = "as-captured" // keeping the captured literal's JSON type and count of decimals
	IntString  Form = "int-string"  // as a string of an integer
	Shortest   Form = "shortest"    // in the fewest digits, an integral value as an integer
)

// Transform is what a row does to its source's value before writing it.
type Transform string

// Floor takes the greatest integer not above the value.
const Floor Transform = "floor"

// Forms and Transforms are the words that a row may state. A row that states none leaves the form to its place.
var (
	Forms      = []Form{AsCaptured, IntString, Shortest}
	Transforms = []Transform{Floor}
)

// Segment is one segment of a template: literal text, a hole that binds the text between Pre and Post, or a selector that
// binds the index of the array member whose string member Prop equals Value. A pointer's literal text and Prop are as the
// pointer escapes them; Value is the string itself.
type Segment struct {
	Pre, Hole, Post string
	Prop, Value     string
	Selector        bool
}

// Place is the place of a row: the templates of a path and of a pointer.
type Place struct {
	Path, Pointer []Segment
}

// Holes are the names of the holes of p, one for each time that it stands there.
func (p Place) Holes() []string {
	var names []string
	for _, s := range slices.Concat(p.Path, p.Pointer) {
		if s.Hole != "" {
			names = append(names, s.Hole)
		}
	}
	return names
}

// ParsePlace reads a row's place, "<path>#<pointer>".
func ParsePlace(at string) (Place, error) {
	if len(at) > MaxText {
		return Place{}, ErrTooLarge
	}
	path, pointer, ok := strings.Cut(at, "#")
	if !ok || !strings.HasPrefix(path, "/") || !strings.HasPrefix(pointer, "/") {
		return Place{}, ErrRow
	}
	var p Place
	var err error
	if p.Path, err = segments(strings.Split(path[1:], "/"), false); err != nil {
		return Place{}, err
	}
	if p.Pointer, err = segments(splitPointer(pointer[1:]), true); err != nil {
		return Place{}, err
	}
	if len(p.Holes()) > maxHoles {
		return Place{}, ErrTooLarge
	}
	return p, nil
}

// ParseSource reads a row's source as literal text and holes in turn. It has only holes of the row's place, and a source
// without any is one that IsSource takes.
func ParseSource(source string, holes []string) ([]Segment, error) {
	if len(source) > MaxText {
		return nil, ErrTooLarge
	}
	prefix := ""
	for _, p := range []string{QuantityPrefix, PartPrefix} {
		if strings.HasPrefix(source, p) {
			prefix = p
		}
	}
	rest := strings.TrimPrefix(source, prefix)
	if rest == "" || prefix == "" && !keyStart.MatchString(rest) || !strings.Contains(rest, "{") && !IsSource(source) {
		return nil, ErrRow
	}
	out := []Segment{{Pre: prefix}}
	for rest != "" {
		i := strings.IndexAny(rest, "{}")
		if i < 0 {
			return append(out, Segment{Pre: rest}), nil
		}
		j := strings.IndexByte(rest, '}')
		if rest[i] != '{' || j < i || !slices.Contains(holes, rest[i+1:j]) {
			return nil, ErrRow
		}
		out = append(out, Segment{Pre: rest[:i]}, Segment{Hole: rest[i+1 : j]})
		rest = rest[j+1:]
	}
	return out, nil
}

// keyStart is the owner that a key other than a quantity's starts with.
var keyStart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*\.`)

// IsSource says whether text, with no hole left in it, is a source: a component's presence, or a key of the machine within
// the characters that a hole may write.
func IsSource(text string) bool {
	if part, ok := strings.CutPrefix(text, PartPrefix); ok {
		return statekey.IsName(part)
	}
	k, err := statekey.Parse(text)
	return err == nil && (k.Class() == statekey.QuantityKey || statekey.IsHoleText(text))
}

// splitPointer cuts a pointer template at each slash outside a selector's quoted value. A quote left open leaves
// a segment no selector reads.
func splitPointer(s string) []string {
	var out []string
	from, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			quoted = !quoted
		case s[i] == '/' && !quoted:
			out, from = append(out, s[from:i]), i+1
		}
	}
	return append(out, s[from:])
}

// segments reads the segments of a path or a pointer. Only a pointer takes a selector.
func segments(parts []string, pointer bool) ([]Segment, error) {
	var out []Segment
	for _, part := range parts {
		seg, ok := parseSegment(part, pointer)
		if !ok {
			return nil, ErrRow
		}
		out = append(out, seg)
	}
	return out, nil
}

func parseSegment(s string, pointer bool) (Segment, bool) {
	if name, sel, ok := strings.Cut(s, `="`); ok && pointer {
		name, prop, ok := strings.Cut(strings.TrimPrefix(name, "{"), ":")
		value, closed := strings.CutSuffix(sel, `"}`)
		if !strings.HasPrefix(s, "{") || !ok || !closed || !holeName(name) || prop == "" ||
			strings.ContainsAny(prop, `"={}`) || strings.Contains(value, `"`) {
			return Segment{}, false
		}
		return Segment{Hole: name, Prop: prop, Value: value, Selector: true}, true
	}
	open, shut := strings.Count(s, "{"), strings.Count(s, "}")
	if open == 0 && shut == 0 && !strings.Contains(s, `"`) {
		return Segment{Pre: s}, true
	}
	i, j := strings.IndexByte(s, '{'), strings.IndexByte(s, '}')
	if open != 1 || shut != 1 || j < i || !holeName(s[i+1:j]) || strings.Contains(s, `"`) {
		return Segment{}, false
	}
	return Segment{Pre: s[:i], Hole: s[i+1 : j], Post: s[j+1:]}, true
}

// holeName says whether s names a hole: a lower-case letter, then up to 15 lower-case letters or digits.
func holeName(s string) bool {
	if s == "" || len(s) > 16 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789") == ""
}
