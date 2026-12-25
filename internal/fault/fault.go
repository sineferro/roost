// SPDX-License-Identifier: BSD-3-Clause

// Package fault is the refusal of a file written by hand: where in it, and the one cause.
package fault

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Error refuses a file for one cause. Line is the file's, zero where it is not known. At is the place, a JSON pointer of the
// file's own keys and of indexes. Why is in words that quote no value of the file, and Kind is the sentinel.
type Error struct {
	Kind    error
	Line    int
	At, Why string
}

func (e *Error) Error() string { return join(e.Kind.Error(), e.Place(), e.Why) }

// Place is the line and the pointer of e as its text gives them, empty where neither is known.
func (e *Error) Place() string {
	line := ""
	if e.Line > 0 {
		line = "line " + strconv.Itoa(e.Line)
	}
	return join(line, e.At)
}

func (e *Error) Unwrap() error { return e.Kind }

// join is the parts that are not empty, a colon between them.
func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), ": ")
}

// New refuses a file as kind for what, which opens with its place where it has one: "/a/b: why".
func New(kind error, what string) *Error {
	if at, why, ok := strings.Cut(what, ": "); ok && strings.HasPrefix(at, "/") {
		return &Error{Kind: kind, At: at, Why: why}
	}
	return &Error{Kind: kind, Why: what}
}

// As is err refusing its file as kind, with its own kind first in the words for why.
func As(kind, err error) error {
	e, ok := err.(*Error) //nolint:errorlint // one that is wrapped has its words already
	if !ok {
		return &Error{Kind: kind, Why: err.Error()}
	}
	return &Error{kind, e.Line, e.At, join(e.Kind.Error(), e.Why)}
}

// Key is a key of a mapping as a pointer writes it. What would break a refusal's one line, or read as the end of its place, is
// written as a URI escapes it.
func Key(key string) string {
	key = strings.NewReplacer("~", "~0", "/", "~1", ": ", "%3A ").Replace(key)
	var b strings.Builder
	for _, c := range key {
		if unicode.IsPrint(c) {
			b.WriteRune(c)
			continue
		}
		for _, octet := range []byte(string(c)) {
			fmt.Fprintf(&b, "%%%02X", octet)
		}
	}
	return b.String()
}

// Under is err with its place put below key, and below index where one is given. An err that is no *Error is as it was.
func Under(err error, key string, index ...int) error {
	at := "/" + key
	for _, i := range index {
		at += "/" + strconv.Itoa(i)
	}
	return Below(err, at)
}

// Below is err with its place put below the place at. An err that is no *Error is as it was.
func Below(err error, at string) error {
	e, ok := err.(*Error) //nolint:errorlint // one that is wrapped has its place already
	if !ok {
		return err
	}
	return &Error{e.Kind, e.Line, at + e.At, e.Why}
}

// Each is the first refusal check gives of the items of the list at key, at its index.
func Each[T any](key string, items []T, check func(T) error) error {
	for i, v := range items {
		if err := check(v); err != nil {
			return Under(err, key, i)
		}
	}
	return nil
}

// Values is the first refusal check gives of the entries of the map at key, at its name, by name, so that a file is always
// refused alike.
func Values[T any](key string, m map[string]T, check func(name string, v T) error) error {
	for _, n := range slices.Sorted(maps.Keys(m)) {
		if err := check(n, m[n]); err != nil {
			return Under(err, key+"/"+Key(n))
		}
	}
	return nil
}
