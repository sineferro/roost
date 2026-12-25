// SPDX-License-Identifier: BSD-3-Clause

package marker_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/sineferro/roost/format/marker"
)

func TestLaterWords(t *testing.T) {
	plain := errors.New("refused")
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"a refusal of another kind", plain, ""},
		{"by a tool of ours", fmt.Errorf("x: %w", &marker.Later{Text: "roost capture v0.9.0", Err: plain}),
			": roost capture v0.9.0 wrote it, and a later release may read it"},
		{"by a text no tool writes, which is not quoted", &marker.Later{Text: "roost capture bmc-lab1", Err: plain},
			": a later release may read it"},
		{"by none", &marker.Later{Err: plain}, ": a later release may read it"},
	} {
		if got := marker.LaterWords(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
