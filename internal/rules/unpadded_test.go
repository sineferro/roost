// SPDX-License-Identifier: BSD-3-Clause

package rules

import "testing"

func TestUnpadded(t *testing.T) {
	for in, want := range map[string]string{
		"\x00\x00rv 7\x00\t": "rv 7", "\u00ff\u00ffrv7\xff\xff": "rv7", "rv7\ufffd ": "rv7", "\xff\ufffd\x00 ": "", "": "",
		"r\x00v": "r\x00v", "\xcc\xee7\xea": "\xcc\xee7\xea", "\u00e9rv\u00e9": "\u00e9rv\u00e9",
	} {
		if got := Unpadded(in); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
}
