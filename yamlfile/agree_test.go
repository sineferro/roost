// SPDX-License-Identifier: BSD-3-Clause

package yamlfile_test

import (
	"strings"
	"testing"
	"time"

	hootl "github.com/sineferro/libhootl/files/yamlfile"
	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/yamlfile"
)

// agreed has a field of each kind that a file is read into.
type agreed struct {
	APIVersion string              `yaml:"apiVersion"`
	Kind       string              `yaml:"kind"`
	N          int32               `yaml:"n"`
	Plain      int                 `yaml:"plain"`
	Small      *uint8              `yaml:"small"`
	Big        uint64              `yaml:"big"`
	F          float64             `yaml:"f"`
	T          string              `yaml:"t"`
	B          bool                `yaml:"b"`
	L          []string            `yaml:"l"`
	Ints       []int               `yaml:"ints"`
	M          map[string]int      `yaml:"m"`
	Rooms      map[string]*room    `yaml:"rooms"`
	Slots      map[int]string      `yaml:"slots"`
	Marks      map[string]struct{} `yaml:"marks"`
	Wait       time.Duration       `yaml:"wait"`
	Own        own                 `yaml:"own"`
	Owns       map[string]own      `yaml:"owns"`
	Word       word                `yaml:"word"`
	Any        any                 `yaml:"any"`
	Node       yaml.Node           `yaml:"node"`
}

type room struct {
	Doors int `yaml:"doors"`
}

const agreedHead = "apiVersion: roost/v1\nkind: Thing\n"

func byRoost(text string) error {
	return yamlfile.New(roomy).Document([]byte(text), "Thing", new(agreed), nil)
}

func byLibhootl(text string) error {
	return hootl.Read(strings.NewReader(text), roomy.Bytes, hootl.Head{Version: "roost/v1", Kind: "Thing"}, nil, new(agreed))
}

// The reader of libhootl, which the files of the other programs go through, takes and refuses what this one does: whoever writes
// files for both learns one set of rules.
func TestAgreesWithLibhootl(t *testing.T) {
	const taken, refused = true, false
	for _, c := range []struct {
		text            string
		roost, libhootl bool
	}{
		{"n: 8", taken, taken},
		{"n: -8", taken, taken},
		{"n: 0x1F", taken, taken},
		{"n: 010", refused, refused},
		{"n: 08", refused, refused},
		{"n: 0o10", refused, refused},
		{"n: 0b10", refused, refused},
		{"n: 1_000", refused, refused},
		{"n: +8", refused, refused},
		{"n: 1.0", refused, refused},
		{"n: 1e3", refused, refused},
		{"n: .inf", refused, refused},
		{"n: '8'", refused, refused},
		{"n: 99999999999", refused, refused},
		{"n: ", taken, taken},
		{"big: 18446744073709551615", taken, taken},
		{"big: 18446744073709551616", refused, refused},
		{"small: 010", refused, refused},
		{"small: 256", refused, refused},
		{"small: -1", refused, refused},
		{"ints: [1, 010]", refused, refused},
		{"m: {a: 1_000}", refused, refused},
		{"rooms: {a: {doors: 010}}", refused, refused},
		{"f: -1.50", taken, taken},
		{"f: 8", taken, taken},
		{"f: .5e-3", taken, taken},
		{"f: 1_0.5", refused, refused},
		{"f: 010", refused, refused},
		{"f: 08", refused, refused},
		{"f: +1.5", refused, refused},
		{"f: .inf", refused, refused},
		{"t: 010", taken, taken},
		{"t: 1.10", taken, taken},
		{"t: 'true'", taken, taken},
		{"t: [a]", refused, refused},
		{"b: 1", refused, refused},
		{"l: [a, b]", taken, taken},
		{"l: [a, null, b]", refused, refused},
		{"l: [a, ~]", refused, refused},
		{"l:\n- a\n-\n", refused, refused},
		{"l:", taken, taken},
		{"m: {a: }", refused, refused},
		{"rooms: {a: }", refused, refused},
		{"rooms: {a: {}}", taken, taken},
		{"marks: {a: }", taken, taken},
		{"any: [null, 010, 1_000]", taken, taken},
		{"node: {a: [null, 010]}", taken, taken},
		{"wait: 5m", taken, taken},
		{"wait: 5", refused, refused},
		{"own: a", taken, taken},
		{"own: 010", refused, refused},
		{"own: 1.10", refused, refused},
		{"owns: {a: }", taken, taken},
		{"word: 010", taken, taken},
		{"t: &a b", refused, refused},
		{"l: [&a b, *a]", refused, refused},
		{"any: {a: &b 1}", refused, refused},
		{"m: {<<: {a: 1}}", refused, refused},
		{"any: {<<: {a: 1}}", refused, refused},
		{"m: {'<<': 1}", taken, taken},
		{"t: !!str 8", taken, taken},
		{"t: !mine a", refused, refused},
		{"t: !!binary YQ==", refused, refused},
		{"t: a\nt: b", refused, refused},
		{"any: {a: 1, 'a': 2}", refused, refused},
		{"other: 1", refused, refused},
		{"rooms: {a: {other: 1}}", refused, refused},
		{"t: a\n---\nt: b", refused, refused},
		{"t: [", refused, refused},
		// Where the two differ.
		{"n: !!float 1", taken, refused},
		{"?", taken, refused},               // a key that is empty, with no value
		{"plain: -8", refused, taken},       // here a number that may be below zero has a type of a stated size
		{"t: true", taken, refused},         // yes and no are texts to both, so true and false surprise there
		{"slots: {010: a}", taken, refused}, // it is the key 8
	} {
		text := agreedHead + c.text + "\n"
		if err := byRoost(text); (err == nil) != c.roost {
			t.Errorf("%q: here it is %v", c.text, err)
		}
		if err := byLibhootl(text); (err == nil) != c.libhootl {
			t.Errorf("%q: libhootl says %v", c.text, err)
		}
	}
	for text, want := range map[string][2]bool{
		"":                                  {refused, refused},
		"~":                                 {refused, refused},
		"[a]":                               {refused, refused},
		"kind: Thing":                       {refused, refused},
		"apiVersion: roost/v2\nkind: Thing": {refused, refused},
		"apiVersion: roost/v1\nkind: Other": {refused, refused},
		"apiVersion: tyto/v1\nkind: Thing":  {taken, refused}, // the old name of roost's format
	} {
		if got := [2]bool{byRoost(text) == nil, byLibhootl(text) == nil}; got != want {
			t.Errorf("%q: here and in libhootl taken %v, want %v", text, got, want)
		}
	}
}
