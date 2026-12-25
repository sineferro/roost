// SPDX-License-Identifier: BSD-3-Clause

package importer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/importer"
	"github.com/sineferro/roost/testing/testkit"
)

// A capture of a format or with a member that this build does not know is refused as one a later release may read, naming the
// build that wrote it. One that is broken is not.
func TestLaterRelease(t *testing.T) {
	const by = ": roost capture v9.1.0 wrote it, and a later release may read it"
	for name, c := range map[string]struct {
		file, old, new string
		cause          error
		end            string
	}{
		"another format": {"capture.json", `"format":1`, `"format":2`, importer.ErrVersion, "this build reads" + by},
		"a member of capture.json": {"capture.json", `{"format":1`, `{"format":1,"added":1`, importer.ErrFile,
			"at capture.json" + by},
		"a member of a request": {"requests.jsonl", `{"seq":1`, `{"added":1,"seq":1`, importer.ErrLine,
			"at requests.jsonl line 1" + by},
		"a value of the wrong kind": {"capture.json", `"role":"bmc"`, `"role":7`, importer.ErrFile, "at capture.json"},
	} {
		dir := captureDir(t, crawlSpec("", "", native(root, serviceRoot)))
		edit := func(name, old, new string) {
			t.Helper()
			file := filepath.Join(dir, name)
			data, err := os.ReadFile(file)
			testkit.Must(t, err)
			if !strings.Contains(string(data), old) {
				t.Fatalf("%s holds no %s: %.200s", name, old, data)
			}
			testkit.Must(t, os.WriteFile(file, []byte(strings.Replace(string(data), old, new, 1)), 0o600))
		}
		edit("capture.json", `"tyto capture 0.5.0"`, `"roost capture v9.1.0"`)
		edit(c.file, c.old, c.new)
		if err := refused(t, dir, importer.Options{}, c.cause); err != nil && !strings.HasSuffix(err.Error(), c.end) {
			t.Errorf("%s: %q, want it to end %q", name, err, c.end)
		}
	}
}
