// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"strings"
	"testing"
)

var drawKey = []byte("tyto-fixtures-sanitize-key-32by!")

// The id is in every identity map, report and stamp there is, and scheme 1 is what their pseudonyms were drawn by: another
// value for either names or draws none of them again.
func TestDrawOf(t *testing.T) {
	const id = "ad92796ec57cba6979a0cc2f8bb864818a0b7d9640cf712e7f7e9715aa42c690"
	if got := DrawOf(drawKey); got != (KeyedDraw{1, id}) {
		t.Errorf("DrawOf = %+v, want scheme 1 and key %s", got, id)
	}
	got, err := Pseudonyms(drawKey, []Original{{Class: Serial, Value: "SN12345678"}, {Class: MAC, Value: "0e:11:22:01:02:03"},
		{Class: Name, Value: "bmc-rack12"}}, Options{})
	if want := "PH14971036 0e:11:22:5a:20:c8 host-7c92fc32"; err != nil || strings.Join(got, " ") != want {
		t.Errorf("scheme 1 draws %q (%v), want %q", strings.Join(got, " "), err, want)
	}
}

// A keyed hash made for a draw is never the key's id: no message of a draw is the id's, whatever it is of.
func TestKeyIDApart(t *testing.T) {
	for _, fields := range [][]string{{"tyto-key-id"}, {""}, {"serial", "tyto-key-id"}} {
		if m := Message(fields...); m[0] < '0' || m[0] > '9' {
			t.Errorf("the message of %q starts with %q, want a digit", fields, m[0])
		}
	}
}

func TestNamed(t *testing.T) {
	for scheme, want := range map[int]bool{-1: false, 0: false, 1: true, 2: true} {
		if got := (Draw{scheme}).Named(); got != want {
			t.Errorf("scheme %d: Named = %v, want %v", scheme, got, want)
		}
	}
}
