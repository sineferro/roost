// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/internal/rules"
)

// The headers that answer a challenge hold no scheme, so a bare word in one is a secret; in a challenge it is a scheme.
func TestChallengeHeadersRedacted(t *testing.T) {
	s := &sweeper{}
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	p := &plan{sw: s, set: &rules.Set{}}
	in := [][2]string{{"WWW-Authenticate", "Negotiate"}, {"Authentication-Info", "s3cretInfo"}}
	want := [][2]string{{"WWW-Authenticate", "Negotiate"}, {"Authentication-Info", "<redacted:10>"}}
	if got, _ := p.headers(&written{}, 0, "respHeaders", in, nil); !slices.Equal(got, want) {
		t.Errorf("the headers became %q, want %q", got, want)
	}
}
