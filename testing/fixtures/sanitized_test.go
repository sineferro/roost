// SPDX-License-Identifier: BSD-3-Clause

package fixtures_test

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/machines"
)

func TestSanitizedTree(t *testing.T) {
	t.Parallel()
	m := machines.Named(t, "plain")
	got := fixtures.SanitizedTree(t, fixtures.CaptureDir, m.Tree(t), fixtures.Tree{Seed: 7, Now: now})
	out := undated(t, got.Dir)
	built := filepath.Join(t.TempDir(), "built")
	if _, err := fixtures.BuildTree(built, fixtures.CaptureDir, m.Tree(t), fixtures.Tree{Seed: 7, Now: now}); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Join(slices.Collect(maps.Values(filesUnder(t, built))), nil)
	for _, id := range m.Machine.Identity {
		if !bytes.Contains(raw, []byte(id.Value)) {
			t.Errorf("the build does not hold the machine's %s %q", id.Class, id.Value)
		}
		for name, data := range filesUnder(t, got.Dir) {
			if bytes.Contains(data, []byte(id.Value)) {
				t.Errorf("%s still holds the machine's %s", name, id.Class)
			}
		}
	}
	again := fixtures.SanitizedTree(t, fixtures.CaptureDir, m.Tree(t), fixtures.Tree{Seed: 7, Now: now})
	if len(out) == 0 || !maps.EqualFunc(out, undated(t, again.Dir), bytes.Equal) {
		t.Error("the build is not repeatable")
	}
}

// undated are the files under dir but capture.json, which dates the run.
func undated(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := filesUnder(t, dir)
	delete(out, "capture.json")
	return out
}

// The caller's TYTO_ settings never reach the sanitizer's run.
func TestSanitizedTreeSettings(t *testing.T) {
	m := machines.Named(t, "plain")
	build := func() fixtures.Sanitized {
		return fixtures.SanitizedTree(t, fixtures.CaptureDir, m.Tree(t), fixtures.Tree{Seed: 7, Now: now})
	}
	plain := build()
	waivers := filepath.Join(t.TempDir(), "waivers")
	if err := os.WriteFile(waivers, []byte("not a waiver file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"TYTO_DROP_ETAGS": "true", "TYTO_WAIVERS": waivers, "TYTO_KEEP_LOGS": "true",
		"TYTO_REPLACE_OUI": "true", "TYTO_TIME_SHIFT": "1h", "TYTO_RULES": "no-such-rules"} {
		t.Setenv(k, v)
	}
	set := build()
	a, b := undated(t, plain.Dir), undated(t, set.Dir)
	if len(a) == 0 || !maps.EqualFunc(a, b, bytes.Equal) {
		t.Error("the caller's settings changed the sanitized output")
	}
}
