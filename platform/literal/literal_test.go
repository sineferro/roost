// SPDX-License-Identifier: BSD-3-Clause

package literal

import (
	"math/big"
	"testing"

	"github.com/sineferro/roost/platform/profile"
)

func TestNumber(t *testing.T) {
	for _, c := range []struct {
		what, lit, v string
		form         profile.Number
		want         string
		ok           bool
	}{
		{"a reading keeps the captured count of decimals, rounded half away from zero", "12.18", "-9.995",
			profile.AsCaptured, "-10.00", true},
		{"an integer literal rounds the reading to a whole number", "44", "45.5", profile.AsCaptured, "46", true},
		{"a quoted literal stays quoted", `"41.625000"`, "41.6", profile.AsCaptured, `"41.600000"`, true},
		{"an unterminated quoted literal is not written", `"0.00`, "0", profile.AsCaptured, "", false},
		{"the shortest form drops trailing zeros", "41.625", "42.000", profile.Shortest, "42", true},
		{"the shortest form writes no string", `"41.6"`, "1", profile.Shortest, "", false},
		{"an integer string writes a rounded string", "41.6", "41.6", profile.IntString, `"42"`, true},
		{"a literal in exponent form keeps it", "3e5", "1", profile.AsCaptured, "1e0", true},
		{"an exponent keeps its mantissa's decimals and its sign and digits", "2.50e+1", "12", profile.AsCaptured, "1.20e+1",
			true},
		{"the shortest form drops an exponent literal's trailing zeros", "2.50e+1", "12", profile.Shortest, "1.2e+1", true},
		{"an exponent literal writes a plain decimal as an exponent", "1.2346e+09", "999996000", profile.AsCaptured,
			"1.0000e+09", true},
		{"a null literal writes the reading as it reads", "null", "1.50", profile.AsCaptured, "1.50", true},
		{"a null literal under the shortest form writes the fewest digits", "null", "1.50", profile.Shortest, "1.5", true},
		{"a literal that is no number is not written", `"abc"`, "1", profile.AsCaptured, "", false},
		{"a lone quote is not written", `"`, "1", profile.AsCaptured, "", false},
		{"a reading that is no plain decimal is not written", "44", "9e401", profile.AsCaptured, "", false},
		{"a quoted literal in exponent form is not written", `"2.5e+1"`, "12", profile.AsCaptured, "", false},
		{"nor is one as an integer string", "2.5e+1", "12", profile.IntString, "", false},
		{"a negative zero is written without its sign", "-0.4", "-0.0", profile.AsCaptured, "0.0", true},
	} {
		t.Run(c.what, func(t *testing.T) {
			got, ok := Number(c.form, []byte(c.lit), c.v)
			if ok != c.ok || string(got) != c.want {
				t.Errorf("Number(%q, %q) = %q, %v; want %q, %v", c.lit, c.v, got, ok, c.want, c.ok)
			}
		})
	}
}

// A report entry's value is a string whatever its form, so one captured as a number or a null gains quotes.
func TestEntryNumber(t *testing.T) {
	for _, c := range []struct {
		what, lit, v string
		form         profile.Number
		want         string
	}{
		{"a string keeps its decimals", `"41.60"`, "7.125", profile.AsCaptured, `"7.13"`},
		{"a string in exponent form keeps it", `"2.50e+1"`, "12", profile.AsCaptured, `"1.20e+1"`},
		{"the shortest exponent form drops the zeros", `"2.50e+1"`, "12", profile.Shortest, `"1.2e+1"`},
		{"an integer string is rounded", `"2.50e+1"`, "12.5", profile.IntString, `"13"`},
		{"a null shows the reading in the fewest digits", "null", "1.50", profile.AsCaptured, `"1.5"`},
		{"a string of no number shows it so too", `"N/A"`, "1.50", profile.AsCaptured, `"1.5"`},
		{"the shortest form drops the reading's zeros", `"41.60"`, "1.50", profile.Shortest, `"1.5"`},
		{"a reading that is no number is not written", `"41.60"`, "x", profile.AsCaptured, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			got, ok := EntryNumber(c.form, []byte(c.lit), c.v)
			if ok != (c.want != "") || string(got) != c.want {
				t.Errorf("EntryNumber(%q, %q) = %q, %v; want %q", c.lit, c.v, got, ok, c.want)
			}
		})
	}
}

func TestFloored(t *testing.T) {
	for v, want := range map[string]string{"2.9": "2", "7": "7", "0.5": "0", "-2.1": "-3", "-2.0": "-2", "-9.5": "-10",
		"-0.5": "-1", "2.59e1": "25"} {
		if got, ok := Floored(v); got != want || !ok {
			t.Errorf("Floored(%s) = %q, %v; want %q", v, got, ok, want)
		}
	}
	for _, v := range []string{"", "x", "-", "1."} {
		if got, ok := Floored(v); ok {
			t.Errorf("Floored(%q) = %q, want it refused as no number", v, got)
		}
	}
}

func TestPlain(t *testing.T) {
	for _, c := range []struct {
		lit, want string
		ok        bool
	}{
		{"2.5e+01", "25", true},
		{"2.50e+1", "25", true},
		{"-1.25e-02", "-0.0125", true},
		{"1.0000000e-1", "0.1", true},
		{"1.2346E+09", "1234600000", true},
		{"0.00e+00", "0", true},
		{"9e-7", "0.0000009", true},
		{"12.5e1", "", false},
		{"0.5e1", "", false},
		{"-0.0e+00", "", false},
		{"1e401", "", false},
		{"1e99999999999999999999", "", false},
		{"1e-401", "", false},
		{"25", "", false},
		{"null", "", false},
		{`"2.5e+01"`, "", false},
		{"e1", "", false},
		{"", "", false},
	} {
		if got, ok := Plain(c.lit); got != c.want || ok != c.ok {
			t.Errorf("Plain(%q) = %q, %v; want %q, %v", c.lit, got, ok, c.want, c.ok)
		}
	}
}

// A reading has one sign to its exponent at most.
func TestNumberOfTwoSigns(t *testing.T) {
	for _, v := range []string{"1e++5", "1e+-5", "1e-+5", "1e--5"} {
		if got, ok := Number(profile.AsCaptured, []byte("44"), v); ok {
			t.Errorf("%s is written as %q, want it refused as no number", v, got)
		}
	}
}

func FuzzPlain(f *testing.F) {
	for _, s := range []string{"2.5e+01", "1.0000000e-1", "-1.25E-02", "0e0", "1e401", "12.5e1", "25", "1e+-5", "1e++5"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, lit string) {
		v, ok := Plain(lit)
		if !ok {
			return
		}
		want, isNum := new(big.Rat).SetString(lit)
		got, plain := new(big.Rat).SetString(v)
		if !isNum || !plain || want.Cmp(got) != 0 {
			t.Fatalf("Plain(%q) = %q, which is another number", lit, v)
		}
		if back, ok := Number(profile.AsCaptured, []byte(lit), v); !ok || string(back) != lit {
			t.Fatalf("%q is written over %q as %q", v, lit, back)
		}
	})
}
