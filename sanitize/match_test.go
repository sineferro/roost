// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var matchSets = []struct {
	texts []string
	ips   []int
}{
	{[]string{"a", "aa", "aaa", "a a", "a a a"}, []int{0, 0, 0, 0, 0}},
	{[]string{"ab", "b", "bab", "a.b", "ba.b"}, []int{0, 0, 0, 0, 0}},
	{[]string{"1.2", "1.2.3", "2.3"}, []int{4, 4, 4}},
	{[]string{"a:b", "b:a", "a"}, []int{6, 6, 0}},
	{[]string{"Ab", "aB", "é", "aé"}, []int{0, 0, 0, 0}},
	{[]string{"-a", "a-", "-"}, []int{0, 0, 0}},
}

// alphabet spans the cases that matter: letters, a separator, a boundary and a letter beyond ASCII.
var alphabet = []string{"a", "b", ".", " ", "é", "1", "2", ":", "-"}

// every calls f with each string of up to n symbols of alphabet.
func every(n int, f func(string)) {
	var walk func(prefix string, left int)
	walk = func(prefix string, left int) {
		f(prefix)
		if left == 0 {
			return
		}
		for _, a := range alphabet {
			walk(prefix+a, left-1)
		}
	}
	walk("", n)
}

func TestMatcher(t *testing.T) {
	t.Run("the sweep takes at each offset the longest bounded match, as found the plain way", func(t *testing.T) {
		for _, set := range matchSets {
			s := sweeperOf(set.texts, set.ips)
			every(5, func(text string) {
				want := wantHits(set.texts, set.ips, text)
				if got := hitsOf(s.runs(text, nil, false)); !slices.Equal(got, want) {
					t.Fatalf("patterns %q in %q: %+v, want %+v", set.texts, text, got, want)
				}
			})
		}
	})
	t.Run("a text matched nowhere in the string is taken nowhere", func(t *testing.T) {
		s := sweeperOf([]string{"S-PLANTED-0001"}, []int{0})
		for _, text := range []string{"", "S-PLANTED-0002", "xS-PLANTED-0001", "S-PLANTED-00011", "S-PLANTED-000"} {
			if got := hitsOf(s.runs(text, nil, false)); len(got) > 0 {
				t.Errorf("%q: %+v", text, got)
			}
		}
	})
	t.Run("the unbounded matcher finds every occurrence, nested and overlapping", func(t *testing.T) {
		for _, set := range matchSets {
			every(5, func(text string) {
				if got, want := gotAll(set.texts, text), wantAll(set.texts, text); !slices.Equal(got, want) {
					t.Fatalf("patterns %q in %q: %v, want %v", set.texts, text, got, want)
				}
			})
		}
	})
}

func FuzzMatcher(f *testing.F) {
	for _, set := range matchSets {
		f.Add(strings.Join(set.texts, "\n"), fmt.Sprint(set.ips), "a a.b ab é aé 1.2.3 a:b:a -a-")
	}
	f.Add("S-PLANTED-0001\nPLANTED", "[0 0]", "xS-PLANTED-0001 PLANTED S-PLANTED-0001")
	f.Fuzz(func(t *testing.T, patterns, kinds, text string) {
		if len(patterns) > 512 || len(text) > 512 {
			return
		}
		texts := slices.DeleteFunc(strings.Split(patterns, "\n"), func(x string) bool { return x == "" })
		ips := make([]int, len(texts))
		for i := range ips {
			ips[i] = []int{0, 4, 6}[(len(kinds)+i)%3]
		}
		got, want := hitsOf(sweeperOf(texts, ips).runs(text, nil, false)), wantHits(texts, ips, text)
		if !slices.Equal(got, want) {
			t.Fatalf("patterns %q in %q: %+v, want %+v", texts, text, got, want)
		}
		if got, want := gotAll(texts, text), wantAll(texts, text); !slices.Equal(got, want) {
			t.Fatalf("every occurrence of %q in %q: %v, want %v", texts, text, got, want)
		}
	})
}
