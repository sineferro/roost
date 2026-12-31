// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

const (
	knownSerial = "RVB2K9Q7741"
	knownSecret = "rv-Pass-4471"
	knownMAC    = "02:00:5e:5a:7e:91"
)

// knowing is a sweeper that knows one serial number, one secret and two addresses.
func knowing(t testing.TB) *sweeper {
	t.Helper()
	s := &sweeper{}
	s.text(identity.Serial, "RVDRAWN0001", knownSerial)
	s.secret(knownSecret, false, nil)
	s.number(identity.MAC, knownMAC, "02:00:5e:11:22:33")
	s.address("10.44.17.93", "203.0.113.7")
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	return s
}

// bytesAs writes every byte of v by format, with sep between.
func bytesAs(v, format, sep string) string {
	var out []string
	for _, c := range []byte(v) {
		out = append(out, fmt.Sprintf(format, c))
	}
	return strings.Join(out, sep)
}

func TestByteArrays(t *testing.T) {
	s := knowing(t)
	list := bytesAs(knownSerial, "%d", ", ")
	for body, want := range map[string]int{
		`{"a": [` + list + `]}`:                                      len(knownSerial),
		`{"a": [[1, 2], [ 0,` + list + `,0 ], "x"]}`:                 len(knownSerial) + 2,
		`["` + bytesAs(knownSecret, "0x%02x", `","`) + `"]`:          len(knownSecret),
		`["` + bytesAs(knownSecret, "%02X", `", "`) + `"]`:           len(knownSecret),
		`["` + bytesAs(knownSecret, "%d", `", "`) + `"]`:             len(knownSecret),
		`{"a": "[` + list + `]"}`:                                    0, // a document of its own, swept as one
		`{"a": [82, 86, 66, 50, 75]}`:                                0,
		`{"a": [` + list + `, 256]}`:                                 0,
		`{"a": [[82,86,66,50],[75,57,81,55],[55,52,49,0]]}`:          12,
		`[["RV", 1], [[82,86,66,50],[75,57,81,55,55,52,49]]]`:        11,
		`{"a": ["dump:", "52 56 42 32 4b 39", "51 37 37 34 31 00"]}`: 2,
		`{"a": ["00000: 52 56 42 32  |RVB2|", "00004: 4b 39 51 37  |K9Q7|", "00008: 37 34 31 00", "0000c: 01 02"]}`: 4,
		// What one string holds its own sweep has.
		`{"a": ["fan 2", "52 56 42 32 4b 39 51 37 37 34 31", "fan 3"]}`: 0,
		`["` + bytesAs(knownSerial, "%02x", " ") + ` zz", "31 z"]`:      0,
		`{"a": [2, 0, 94, 90, 126, 145]}`:                               6,
		`{"a": [2, 0, 94, 90, 126, -111]}`:                              6, // bytes with a sign
		`{"a": [17, 2, 0, 94, 90, 126, 145, 7]}`:                        8,
		`{"a": [0, 10, 44, 17, 93]}`:                                    5,
		`{"a": [10, 44, 17, 93, 0, 0]}`:                                 0,
		`{"a": {"b": 82, "c": 86, "d": 66, "e": 50}}`:                   0,
		`{"a": [82, 86`:             0,
		`{"a": [[` + list + `], [1`: len(knownSerial), // a document that is cut short
		`["`:                        0,
	} {
		all, first := s.byteArrays([]byte(body))
		if len(all) != want || len(first) != min(want, 1) {
			t.Errorf("%s: %d elements in %d arrays, want %d", body, len(all), len(first), want)
		}
	}
}

// FuzzByteArrays fuzzes the reading of numbers in a document: each that is told of stands in it.
func FuzzByteArrays(f *testing.F) {
	for _, s := range []string{"[82,-1,\"0x5\"]", `[[82,86],["52 56 42","32 4b"],{"a":[1]}]`, `["0010: 5  |a|", "0x"]`, `["`,
		`[` + bytesAs(knownSerial, "%d", ", ") + `]`} {
		f.Add(s)
	}
	s := knowing(f)
	f.Fuzz(func(t *testing.T, in string) {
		all, _ := s.byteArrays([]byte(in))
		for at := range all {
			if at >= len(in) {
				t.Fatalf("%q has an element at %d", in, at)
			}
		}
	})
}
