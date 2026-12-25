// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/testkit"
)

// A waiver file of a later version is refused for its version, whatever else it holds, and any other for its form.
func TestWaiversVersion(t *testing.T) {
	for text, want := range map[string]string{
		`{"waivers": 3, "added": 1}`: errWaiversVersion.Error(),
		`{"waivers": 1}`:             "the waiver file is not as required",
		`{"waivers": 2, "added": 1}`: "the waiver file is not as required",
	} {
		file := filepath.Join(t.TempDir(), "w.jsonl")
		testkit.Must(t, os.WriteFile(file, []byte(text+"\n"), 0o600))
		if _, _, err := lists("", file); err == nil || err.Error() != want || exit.Code(err) != int(exit.Usage) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}
