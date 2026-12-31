// SPDX-License-Identifier: BSD-3-Clause

package binding

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Reserved are the names that no hole of a pattern has, as a text that a pattern's holes fill has other uses for them: the value
// that a key took, the number of a limit, and the two resources that a path may start at.
var Reserved = []string{"value", "limit", "system", "manager"}

// Holes are the names of the holes of a pattern, each once. A pattern is a key, or a part of one as a signal's id, that has a
// hole for some of it, at most one between two dots: {i}, as in gpu{i}.temp0, is a number, of digits or of digits, a dot and
// digits, and {port*} is one or more characters that are neither a dot nor a colon, so that it is never the class before a
// key's name. No text fits a pattern in two ways.
func Holes(pattern string) ([]string, error) {
	if len(pattern) > MaxText {
		return nil, ErrTooLarge
	}
	var names []string
	var segs []Segment
	for part := range strings.SplitSeq(pattern, ".") {
		s, ok := parseSegment(part, false)
		if !ok || slices.Contains(Reserved, s.Hole) || !keyText(s.Pre) || !keyText(s.Post) || strings.Contains(s.Post, ":") {
			return nil, ErrRow
		}
		if s.Hole != "" && !slices.Contains(names, s.Hole) {
			names = append(names, s.Hole)
		}
		segs = append(segs, s)
	}
	switch {
	case !sameKind(segs):
		return nil, ErrRow
	case len(names) > maxHoles:
		return nil, ErrTooLarge
	case !oneWay(segs):
		return nil, ErrTwoWays
	}
	return names, nil
}

// oneWay says whether it is plain where each number of a pattern ends. A dot may be in a number or after it: {i}.{n} has two ways
// to read 1.2.3, and {i}a.{n} one to read 1.2a.3. One number alone is always plain, by how many dots the text has.
func oneWay(segs []Segment) bool {
	ends, plain := true, true // whether the last hole has its end, and all before it had theirs
	for _, s := range segs {
		ends = ends || marks(s.Pre)
		if s.Hole == "" {
			continue
		}
		if plain = plain && ends; !plain && !s.Any {
			return false
		}
		ends = s.Any || marks(s.Post)
	}
	return true
}

// marks says whether s has a character that no number has.
func marks(s string) bool { return strings.Trim(s, "0123456789.") != "" }

// keyText says whether the literal text s may stand in a pattern: no blank and no control character.
func keyText(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f })
}

// Match binds the holes of a pattern to what stands for them in text, or says that text does not fit it. A hole that the pattern
// has twice stands for the same text.
func Match(pattern, text string) (map[string]string, bool) {
	if !strings.Contains(pattern, "{") {
		return nil, pattern == text
	}
	held, fits := fit(pattern, text, nil)
	if !fits {
		return nil, false
	}
	bound := make(map[string]string, len(held))
	for _, h := range held {
		bound[h.name] = h.text
	}
	return bound, true
}

type filled struct{ name, text string }

// fit is held and what the holes of pattern stand for in text, where it fits.
func fit(pattern, text string, held []filled) ([]filled, bool) {
	pre, rest, holed := strings.Cut(pattern, "{")
	text, begins := strings.CutPrefix(text, pre)
	if !holed || !begins {
		return held, begins && text == ""
	}
	name, rest, _ := strings.Cut(rest, "}")
	s := Segment{}
	name, s.Any = strings.CutSuffix(name, "*")
	most := len(text) - len(strings.TrimLeft(text, "0123456789."))
	if s.Any {
		if most = strings.IndexAny(text, ".:"); most < 0 {
			most = len(text)
		}
	}
	twice := slices.IndexFunc(held, func(h filled) bool { return h.name == name })
	for n := most; n > 0; n-- {
		is := text[:n]
		if !s.Takes(is) || twice >= 0 && held[twice].text != is {
			continue
		}
		if all, fits := fit(rest, text[n:], append(held, filled{name, is})); fits {
			return all, true
		}
	}
	return nil, false
}

var hole = regexp.MustCompile(`\{[^{}]*\}`)

// Sample is a text that fits a pattern whose holes have each a name of their own.
func Sample(pattern string) string {
	return hole.ReplaceAllStringFunc(pattern, func(at string) string {
		if strings.HasSuffix(at, "*}") {
			return "any"
		}
		return "1"
	})
}

// Named is a pattern as a text that Fill fills.
func Named(pattern string) string { return strings.ReplaceAll(pattern, "*}", "}") }

// maxDecimals is the most decimals that a text asks a number to be written with, those that a signal has.
const maxDecimals = 6

var placeholder = regexp.MustCompile(`\{([a-z][a-z0-9]{0,15})(?::([0-` + strconv.Itoa(maxDecimals) + `]))?\}`)

// Placeholders are the names that text has a placeholder for, each once: {name}, or {name:6} for a number that is written with so
// many decimals. A brace that is of none is refused.
func Placeholders(text string) ([]string, error) {
	if strings.ContainsAny(placeholder.ReplaceAllString(text, ""), "{}") {
		return nil, ErrRow
	}
	var names []string
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(names, m[1]) {
			names = append(names, m[1])
		}
	}
	return names, nil
}

// Fill is text with the placeholders that values has a text for replaced, and the others as they are. Decimals are written of a
// number alone, rounded as printf does; any other text is written whole.
func Fill(text string, values map[string]string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	return placeholder.ReplaceAllStringFunc(text, func(at string) string {
		name, decimals, asked := strings.Cut(at[1:len(at)-1], ":")
		v, ok := values[name]
		if !ok {
			return at
		}
		if n, err := strconv.ParseFloat(v, 64); asked && err == nil {
			d, _ := strconv.Atoi(decimals)
			return strconv.FormatFloat(n, 'f', d, 64)
		}
		return v
	})
}
