// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"slices"
	"strings"
	"testing"
)

var shapes = []struct {
	text, form string
	numbers    []string
}{
	{"FAN_P12V_TEMP_C critical high threshold assert. Reading=111.000000 Threshold=110.000000.",
		"FAN_P12V_TEMP_C critical high threshold assert. Reading=# Threshold=#.", []string{"111.000000", "110.000000"}},
	{"P1V8 is 1.8", "P1V8 is #", []string{"1.8"}},
	{"Fan 3 stopped at -4,5 (12%)", "Fan # stopped at #,# (#%)", []string{"3", "-4", "5", "12"}},
	{"at 12:00:05", "at #:#:#", []string{"12", "00", "05"}},
	{"version 1.2.3 of 12V and sda-1", "version 1.2.3 of 12V and sda-1", nil},
	{"a # and 7", "a # and #", []string{"7"}},
	{"", "", nil},
	{"5.", "#.", []string{"5"}},
}

func TestShape(t *testing.T) {
	for _, c := range shapes {
		pieces, numbers := shape(c.text)
		if form := strings.Join(pieces, "#"); form != c.form || !slices.Equal(numbers, c.numbers) {
			t.Errorf("shape(%q) = %q, %q; want %q, %q", c.text, strings.Join(pieces, "#"), numbers, c.form, c.numbers)
		}
	}
}

func TestWords(t *testing.T) {
	if !strings.Contains(words("FAN_P12V_TEMP_C critical high"), words("FAN P12V  TEMP-C")) {
		t.Error("a name is not found where it is spelled with other marks")
	}
	if strings.Contains(words("CPU10 Temp"), words("CPU1")) {
		t.Error("a name is found in a longer word")
	}
}

func FuzzShape(f *testing.F) {
	for _, c := range shapes {
		f.Add(c.text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		pieces, numbers := shape(text)
		if len(pieces) != len(numbers)+1 || fill(pieces, numbers) != text {
			t.Fatalf("%q is not %q with %q between", text, pieces, numbers)
		}
	})
}
