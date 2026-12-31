// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

// moved are the settings of the file alone, each with a value the file may give.
var moved = []struct{ name, value string }{
	{"waivers", "waivers.txt"}, {"keep-logs", "true"}, {"replace-oui", "true"},
	{"time-shift", "1h"}, {"drop-etags", "true"}, {"max-input", strconv.FormatInt(5<<30, 10)},
	{"max-body", strconv.FormatInt(128<<20, 10)},
}

func TestMovedFlagsAreRefused(t *testing.T) {
	t.Parallel()
	in, _ := slimBuild(t)
	key := keyFile(t, testKey)
	dir := t.TempDir()
	for _, f := range moved {
		t.Run(f.name, func(t *testing.T) {
			out := filepath.Join(dir, f.name)
			want := "tyto capture sanitize: unknown flag --" + f.name + ": see tyto capture sanitize --help\n"
			var stdout, stderr strings.Builder
			args := []string{"--in", in, "--out", out, "--key", key, "--" + f.name + "=" + f.value}
			if err := invoked(t.Context(), config.Env{Stdout: &stdout, Stderr: &stderr}, args...); exit.Code(err) != 2 ||
				stderr.String() != want || !absent(t, out) {
				t.Errorf("--%s: exit %d, stderr %q; want 2, %q and no output", f.name, exit.Code(err), stderr.String(),
					want)
			}
		})
	}
	t.Run("the line without them runs", func(t *testing.T) {
		out := filepath.Join(dir, "control")
		if r := runCommand(t, "--in", in, "--out", out, "--key", key); r.code != 0 && r.code != 1 {
			t.Errorf("exit %d, want 0 or 1 (stderr %q)", r.code, r.stderr)
		}
	})
}
