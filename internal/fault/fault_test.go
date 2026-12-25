// SPDX-License-Identifier: BSD-3-Clause

package fault_test

import (
	"errors"
	"testing"

	"github.com/sineferro/roost/internal/fault"
)

func TestPlaces(t *testing.T) {
	kind, other := errors.New("is not valid"), errors.New("other")
	odd := func(n int) error {
		if n%2 == 0 {
			return nil
		}
		return &fault.Error{Kind: kind, At: "/n", Why: "odd"}
	}
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"no place":               {&fault.Error{Kind: kind, Why: "odd"}, "is not valid: odd"},
		"a key and indexes":      {fault.Under(odd(1), "a", 2, 3), "is not valid: /a/2/3/n: odd"},
		"the first item refused": {fault.Each("list", []int{2, 1, 3}, odd), "is not valid: /list/1/n: odd"},
		"a line":                 {&fault.Error{Kind: kind, Line: 3, At: "/n", Why: "odd"}, "is not valid: line 3: /n: odd"},
		"a place and no cause":   {&fault.Error{Kind: kind, At: "/n"}, "is not valid: /n"},
		"a text with its place":  {fault.New(kind, "/a/b: odd"), "is not valid: /a/b: odd"},
		"a text with none":       {fault.New(kind, "odd: /a"), "is not valid: odd: /a"},
		"another kind": {fault.Under(fault.As(kind, &fault.Error{Kind: other, At: "/n"}), "a/b"),
			"is not valid: /a/b/n: other"},
		"an entry of a map": {fault.Values("map", map[string]int{"b": 1, "a": 2},
			func(_ string, n int) error { return odd(n) }), "is not valid: /map/b/n: odd"},
	} {
		if !errors.Is(c.err, kind) || c.err.Error() != c.want {
			t.Errorf("%s: %v, want %q", name, c.err, c.want)
		}
	}
	if err := fault.Under(other, "a"); err != other { //nolint:errorlint // the very same
		t.Errorf("another error became %v", err)
	}
	if err := fault.Each("list", []int{2, 4}, odd); err != nil {
		t.Errorf("items that hold: %v", err)
	}
	var last string
	_ = fault.Values("map", map[string]int{"c": 0, "a": 0, "b": 0}, func(n string, _ int) error {
		last += n
		return nil
	})
	if last != "abc" {
		t.Errorf("a map is read in the order %q, want that of its names", last)
	}
}

// A place is one line with one end, whatever keys the file has.
func TestKey(t *testing.T) {
	for key, want := range map[string]string{
		"plain-key_1":  "plain-key_1",
		"two words":    "two words",
		"{system}/a~b": "{system}~1a~0b",
		"a:b:":         "a:b:",
		"a: b":         "a%3A b",
		"0\n\n0\u2028": "0%0A%0A0%E2%80%A8",
		"\u00e9":       "\u00e9",
	} {
		if got := fault.Key(key); got != want {
			t.Errorf("Key(%q) = %q, want %q", key, got, want)
		}
	}
}
