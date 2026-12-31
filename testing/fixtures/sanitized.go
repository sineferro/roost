// SPDX-License-Identifier: BSD-3-Clause

package fixtures

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/build"
)

// SanitizeKey is the key SanitizedTree sanitizes with: fixed, so a build's pseudonyms are the same every run.
var SanitizeKey = []byte("tyto-fixtures-sanitize-key-32by!")

// Sanitized is a capture directory as tyto capture sanitize leaves it, the marker taken off by the sanitizer.
type Sanitized struct {
	Dir      string
	Manifest Manifest // the build's, naming the values as planted, before the sanitizer replaced them
}

// SanitizedTree builds a machine's tree as BuildTree does, as a capture directory, and runs the sanitizer on it with
// SanitizeKey, failing tb unless the run is clean. form is CaptureDir or CaptureDirPasses.
func SanitizedTree(tb testing.TB, form Form, t *build.Tree, o Tree) Sanitized {
	tb.Helper()
	in := builtIn(tb, form)
	m, err := BuildTree(in, form, t, o)
	if err != nil {
		tb.Fatal(err)
	}
	return sanitizeBuilt(tb, in, m)
}

// builtIn is a path under a new directory for the build of a capture directory form.
func builtIn(tb testing.TB, form Form) string {
	tb.Helper()
	if form != CaptureDir && form != CaptureDirPasses {
		tb.Fatalf("fixtures: form %d is no capture directory", form)
	}
	return filepath.Join(tb.TempDir(), "built")
}

// sanitizeBuilt runs the sanitizer on the build in, which sits in a directory of the test's own.
func sanitizeBuilt(tb testing.TB, in string, m Manifest) Sanitized {
	tb.Helper()
	tmp := filepath.Dir(in)
	key := filepath.Join(tmp, "sanitize.key")
	if err := os.WriteFile(key, SanitizeKey, 0o600); err != nil {
		tb.Fatal(err)
	}
	out := filepath.Join(tmp, "sanitized")
	var said bytes.Buffer
	err := sanitize.Run(tb.Context(), in, sanitize.Settings{Key: key, Out: out, Report: filepath.Join(tmp, "report.json"),
		Name: "sanitize", Stdout: &said})
	if err != nil {
		tb.Fatalf("fixtures: the sanitizer on the build: %v\n%s", err, said.String())
	}
	return Sanitized{Dir: out, Manifest: m}
}
