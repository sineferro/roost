// SPDX-License-Identifier: BSD-3-Clause

package binding_test

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/binding"
)

func TestHoles(t *testing.T) {
	for _, c := range []struct {
		pattern string
		want    []string
		err     error
	}{
		{"host.power", nil, nil},
		{"l:gpu{i}.temp{n}.upper-critical", []string{"i", "n"}, nil},
		{"a{i}.b{i}", []string{"i"}, nil},
		{"host.cable.{port*}", []string{"port"}, nil},
		{"gpu{i}.{what*}", []string{"i", "what"}, nil},
		{"{part*}.lane{i}", []string{"part", "i"}, nil},
		{"{i}.{n}", nil, binding.ErrTwoWays},
		{"{i}.{i}", nil, binding.ErrTwoWays},
		{"gpu{i}.5{n}", nil, binding.ErrTwoWays},
		{"gpu{i}.{what*}.temp.{n}", nil, binding.ErrTwoWays},
		{"gpu{i}a.{what*}.{n}", []string{"i", "what", "n"}, nil},
		{"gpu{i}.a{i*}", nil, binding.ErrRow},
		{"{c*}:gpu1.absent", nil, binding.ErrRow},
		{"gpu{i**}.temp0", nil, binding.ErrRow},
		{"gpu{*}.temp0", nil, binding.ErrRow},
		{"gpu{i}{n}.temp0", nil, binding.ErrRow},
		{"gpu{i.temp0", nil, binding.ErrRow},
		{"gpu{I}.temp0", nil, binding.ErrRow},
		{"gpu{value}.temp0", nil, binding.ErrRow},
		{"gpu{limit}.temp0", nil, binding.ErrRow},
		{"{system}.power", nil, binding.ErrRow},
		{"gpu {i}.temp0", nil, binding.ErrRow},
		{strings.Repeat("a", binding.MaxText+1), nil, binding.ErrTooLarge},
	} {
		if got, err := binding.Holes(c.pattern); !slices.Equal(got, c.want) || !errors.Is(err, c.err) {
			t.Errorf("Holes(%q) = %v, %v; want %v, %v", c.pattern, got, err, c.want, c.err)
		}
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		want          map[string]string
		fits          bool
	}{
		{"host.power", "host.power", nil, true},
		{"host.power", "host.powers", nil, false},
		{"l:gpu{i}.temp0.upper-critical", "l:gpu12.temp0.upper-critical", map[string]string{"i": "12"}, true},
		{"l:gpu{i}.temp0.upper-critical", "l:gpu12.temp0.upper-fatal", nil, false},
		{"l:gpu{i}.temp0", "l:gpu.temp0", nil, false},
		{"gpu{i}.temp0", "gpu1.5.temp0", map[string]string{"i": "1.5"}, true},
		{"gpu{i}.temp0", "gpu1-hbm.temp0", nil, false},
		{"gpu{i}.temp0", "gpu1.5.2.temp0", nil, false},
		{"gpu{i}.temp0", "gpu1..temp0", nil, false},
		{"gpu{i}.temp0", "gpu.5.temp0", nil, false},
		{"gpu{i}.temp0", "gpu-1.temp0", nil, false},
		{"gpu{i}.temp0", "gpu1e3.temp0", nil, false},
		{"gpu{i}", "gpu1.5", map[string]string{"i": "1.5"}, true},
		{"gpu{i}", "gpu1.", nil, false},
		{"gpu{i}.5", "gpu1.5", map[string]string{"i": "1"}, true},
		{"gpu{i}.5", "gpu1.5.5", map[string]string{"i": "1.5"}, true},
		{"gpu{i}5", "gpu155", map[string]string{"i": "15"}, true},
		{"{part*}.x{b}y", "p.x1y", map[string]string{"part": "p", "b": "1"}, true},
		{"{part*}.x{b}y", "p.xy", nil, false},
		{"{part*}.{i}", "p.1.5", map[string]string{"part": "p", "i": "1.5"}, true},
		{"gpu{i}.{what*}", "gpu1.5.temp0", map[string]string{"i": "1.5", "what": "temp0"}, true},
		{"gpu{i}.{what*}", "gpu1.5", map[string]string{"i": "1", "what": "5"}, true},
		{"gpu{i}.temp{i}", "gpu1.temp1", map[string]string{"i": "1"}, true},
		{"gpu{i}.temp{i}", "gpu1.temp2", nil, false},
		{"host.cable.{port*}", "host.cable.P1", map[string]string{"port": "P1"}, true},
		{"host.cable.{port*}", "host.cable.P1.2", nil, false},
		{"host.{word*}", "host", nil, false},
		{"{part*}.", "0.0", nil, false},
		{"{part*}.power", "q:gpu1.power", nil, false},
		{"{part*}.temp0.upper-critical", "l:gpu1.temp0.upper-critical", nil, false},
		{"q:{part*}.power", "q:gpu1.power", map[string]string{"part": "gpu1"}, true},
	} {
		if got, fits := binding.Match(c.pattern, c.text); fits != c.fits || fits && !maps.Equal(got, c.want) {
			t.Errorf("Match(%q, %q) = %v, %v; want %v, %v", c.pattern, c.text, got, fits, c.want, c.fits)
		}
	}
}

func TestFill(t *testing.T) {
	values := map[string]string{"i": "3", "value": "111.0", "limit": "{i}", "word": "on"}
	for text, want := range map[string]string{
		"GPU{i} at {value}":     "GPU3 at 111.0",
		"{value:6} {value:0}":   "111.000000 111",
		"{word:2}":              "on",
		"{limit}":               "{i}",
		"{system}/Sensors/{i}s": "{system}/Sensors/3s",
		"none":                  "none",
	} {
		if got := binding.Fill(text, values); got != want {
			t.Errorf("Fill(%q) = %q, want %q", text, got, want)
		}
	}
	if got := binding.Fill("{value:1}", map[string]string{"value": "-61.45"}); got != "-61.5" {
		t.Errorf("a number is rounded to %q", got)
	}
}

func TestPlaceholders(t *testing.T) {
	for text, want := range map[string][]string{"a": nil, "{i}{value:6}{i}": {"i", "value"}, "{value:7}": {"!"}, "{": {"!"},
		"}": {"!"}, "{I}": {"!"}, "{i*}": {"!"}, "{value:}": {"!"}, "{{i}}": {"!"}} {
		got, err := binding.Placeholders(text)
		if err != nil {
			got = []string{"!"}
		}
		if !slices.Equal(got, want) {
			t.Errorf("Placeholders(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestPatternOf(t *testing.T) {
	at, err := binding.ParsePlace(`/a/{part*}#/T/{i:Name="x"}/G{n}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := at.PatternOf("q:{part}.temp{n}.{i}"); got != "q:{part*}.temp{n}.{i}" {
		t.Errorf("the source is the pattern %q", got)
	}
}

func TestSample(t *testing.T) {
	for pattern, want := range map[string]string{"P{n}": "P1", "{port*}": "any", "{a*}.{n}": "any.1", "P1": "P1"} {
		if got := binding.Sample(pattern); got != want {
			t.Errorf("Sample(%q) = %q, want %q", pattern, got, want)
		}
	}
}

var isNumber = regexp.MustCompile(`^[0-9]+([.][0-9]+)?$`)

// ways is in how many ways text fits pattern, by trying every text for every hole.
func ways(pattern, text string, bound map[string]string) int {
	pre, rest, holed := strings.Cut(pattern, "{")
	text, begins := strings.CutPrefix(text, pre)
	if !holed || !begins {
		return map[bool]int{true: 1}[begins && !holed && text == ""]
	}
	hole, rest, _ := strings.Cut(rest, "}")
	name, any := strings.CutSuffix(hole, "*")
	n := 0
	for end := 1; end <= len(text); end++ {
		is := text[:end]
		was, twice := bound[name]
		if twice && was != is || any && strings.ContainsAny(is, ".:") || !any && !isNumber.MatchString(is) {
			continue
		}
		next := maps.Clone(bound)
		next[name] = is
		n += ways(rest, text[end:], next)
	}
	return n
}

// A pattern that is taken fits a text in one way at most, and filled with what it bound it is that text.
func FuzzPattern(f *testing.F) {
	f.Add("l:gpu{i}.temp0.upper-critical", "l:gpu12.temp0.upper-critical", "{value:6} of {i}")
	f.Add("gpu{i}.temp{i}", "gpu1.temp1", "{{i}}")
	f.Add("host.cable.{port*}", "host.cable.P1", "{port:3}")
	f.Add("{i}.{n}", "1.2.3", "{i}")
	f.Add("{i}a.{p*}.{n}", "1.5a.2.3.4", "{i}")
	f.Add("{i}.{p*}.temp.{q*}.{n}", "1.2.temp.temp.4.5", "{i}")
	f.Fuzz(func(t *testing.T, pattern, text, message string) {
		names, err := binding.Holes(pattern)
		if err != nil || len(pattern) > 64 || len(text) > 32 {
			return
		}
		bound, fits := binding.Match(pattern, text)
		if n := ways(pattern, text, map[string]string{}); n > 1 || fits != (n == 1) {
			t.Fatalf("%q fits %q in %d ways, and Match says %v", text, pattern, n, fits)
		}
		if !fits {
			return
		}
		if got := binding.Fill(binding.Named(pattern), bound); got != text || len(bound) != len(names) {
			t.Fatalf("%q fits %q with %v, which fill it as %q", text, pattern, bound, got)
		}
		asked, err := binding.Placeholders(message)
		if err != nil {
			return
		}
		filled := binding.Fill(message, bound)
		if len(asked) == 0 && filled != message {
			t.Fatalf("%q, which asks for nothing, is filled as %q", message, filled)
		}
	})
}
