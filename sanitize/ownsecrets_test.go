// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redact/credential"
)

// A line has the search of its own secrets, prepared once for lines in a row that have the same.
func TestOwnSecretsOfEachLine(t *testing.T) {
	in := &traceIn{own: map[int][]string{0: {"rvToken1"}, 1: {"rvToken1"}, 2: {"rvToken2", "rvToken1"}, 3: {"rvToken2"}}}
	const text = "rvToken1 rvToken2"
	both := redaction(8) + " " + redaction(8)
	var last *credential.Scrub
	first, second := redaction(8)+" rvToken2", "rvToken1 "+redaction(8)
	for k, want := range []string{first, first, both, second, text} {
		s, err := in.ownSecrets(k)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.String(text); got != want {
			t.Errorf("line %d: %q, want %q", k, got, want)
		}
		if (s == last) != (k == 1) {
			t.Errorf("line %d: the search is the last line's: %v", k, s == last)
		}
		last = s
	}
	in.own[5] = slices.Repeat([]string{strings.Repeat("r", 1<<15)}, 33)
	if _, err := in.ownSecrets(5); !errors.Is(err, errTraceSecrets) {
		t.Errorf("more than 1 MiB of secrets: %v", err)
	}
}

// BenchmarkOwnSecrets prepares the search for a token that every line of a trace has.
func BenchmarkOwnSecrets(b *testing.B) {
	for _, n := range []int{32, 1024, 4096} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			token := strings.Repeat("rV7-", n/4)
			t := &traceIn{own: map[int][]string{0: {token}, 1: {token}}}
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if _, err := t.ownSecrets(i % 2); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
