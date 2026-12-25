// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

func TestEscapeNonUTF8(t *testing.T) {
	for in, want := range map[string]struct {
		out string
		raw bool
	}{
		"":               {"", false},
		"OK":             {"OK", false},
		`C:\temp`:        {`C:\temp`, false},
		"caf\u00e9":      {"caf\u00e9", false},
		"caf\xe9":        {`caf\xe9`, true},
		"\xff\\\x00":     {`\xff\\` + "\x00", true},
		"\xe2\x82":       {`\xe2\x82`, true},
		"ok \u00e9 \xc3": {"ok \u00e9 " + `\xc3`, true},
	} {
		if out, raw := capdir.EscapeNonUTF8(in); out != want.out || raw != want.raw {
			t.Errorf("EscapeNonUTF8(%q) = %q, %v; want %q, %v", in, out, raw, want.out, want.raw)
		}
	}
}

func TestRedactionLen(t *testing.T) {
	for in, want := range map[string]struct {
		n  int
		ok bool
	}{
		"<redacted:12>":        {12, true},
		"<redacted:0>":         {0, true},
		"":                     {0, false},
		"<redacted:012>":       {0, false},
		"<redacted:12>x":       {0, false},
		"Bearer <redacted:12>": {0, false},
	} {
		if n, ok := capdir.RedactionLen(in); n != want.n || ok != want.ok {
			t.Errorf("RedactionLen(%q) = %d, %v; want %d, %v", in, n, ok, want.n, want.ok)
		}
	}
}
