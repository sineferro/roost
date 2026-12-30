// SPDX-License-Identifier: BSD-3-Clause

package naming_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/format/naming"
)

func TestNames(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	for _, c := range []struct {
		name         string
		valid, short bool
	}{
		{"a", true, true}, {"0", true, true}, {"L1.2_b-C", true, true}, {long(64), true, true},
		{long(65), true, false}, {long(128), true, false}, {long(129), false, false},
		{"", false, false}, {".a", false, false}, {"-a", false, false}, {"_a", false, false}, {"a b", false, false},
		{"a/b", false, false}, {"a\n", false, false}, {"\u00e9", false, false},
	} {
		if valid, short := naming.Valid(c.name), naming.ValidShort(c.name); valid != c.valid || short != c.short {
			t.Errorf("%q: valid %t, short %t; want %t, %t", c.name, valid, short, c.valid, c.short)
		}
		if got := naming.ValidFile(c.name + ".yaml"); got != c.valid || naming.ValidFile(c.name) {
			t.Errorf("%q: %t with .yaml, want %t, and none without it", c.name, got, c.valid)
		}
	}
}

func TestValidSanitizer(t *testing.T) {
	for name, want := range map[string]bool{"a": true, "0-a_b": true, strings.Repeat("a", 64): true,
		strings.Repeat("a", 65): false,
		"":                      false, "-a": false, "_a": false, "A": false, "a.b": false, "a/b": false, "a\n": false} {
		if got := naming.ValidSanitizer(name); got != want {
			t.Errorf("%q: %t, want %t", name, got, want)
		}
	}
}
