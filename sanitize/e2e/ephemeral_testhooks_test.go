// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/sanitize"
)

// drawn records each key a run draws, and returns them with what stops the recording.
func drawn(t *testing.T) *[][]byte {
	t.Helper()
	var keys [][]byte
	sanitize.OnKey(func(k []byte) { keys = append(keys, bytes.Clone(k)) })
	t.Cleanup(func() { sanitize.OnKey(nil) })
	return &keys
}

// keyForms are the notations of a key a file or a message could hold it in.
func keyForms(k []byte) []string {
	return []string{string(k), hex.EncodeToString(k), strings.ToUpper(hex.EncodeToString(k)),
		base64.StdEncoding.EncodeToString(k), base64.URLEncoding.EncodeToString(k), base64.RawStdEncoding.EncodeToString(k)}
}

func TestEphemeralKeyHooks(t *testing.T) {
	in, _ := slimBuild(t)
	own := slimWaivers(t)

	t.Run("a run with no key draws one fresh key of 32 bytes, and an explicit key draws none", func(t *testing.T) {
		keys := drawn(t)
		unkeyed(t, in, "--keep-logs")
		unkeyed(t, in, "--keep-logs")
		if len(*keys) != 2 || len((*keys)[0]) != 32 || len((*keys)[1]) != 32 || bytes.Equal((*keys)[0], (*keys)[1]) ||
			bytes.Equal((*keys)[0], make([]byte, 32)) {
			t.Fatalf("two runs drew %d keys, want two different ones of 32 bytes", len(*keys))
		}
		sanitized(t, in, testKey, "--keep-logs")
		if len(*keys) != 2 {
			t.Error("a run with a key drew one")
		}
	})

	t.Run("the key a run draws is the key it sanitizes with", func(t *testing.T) {
		sanitize.OnKey(func(k []byte) { copy(k, testKey) })
		t.Cleanup(func() { sanitize.OnKey(nil) })
		a, _ := unkeyed(t, in, "--keep-logs")
		b, _ := sanitized(t, in, testKey, "--keep-logs")
		if !maps.EqualFunc(files(t, a), files(t, b), bytes.Equal) {
			t.Error("a run that drew a key differs from a run given the same bytes")
		}
	})

	t.Run("the key is written nowhere: no file, no report, no message", func(t *testing.T) {
		keys := drawn(t)
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		repo := aRoost(t)
		before := snapshot(t, repo)
		work := outsideTrees(t)
		t.Chdir(work)
		beforeWork := snapshot(t, work)
		r := runCommand(t, "--in", in, "--waivers", own, "--roost", repo)
		if r.code != 0 {
			t.Fatalf("exited %d, want 0 (stderr %q)", r.code, r.stderr)
		}
		refusal := runCommand(t, "--in", in, "--waivers", filepath.Join(work, "none"), "--roost", repo)
		if refusal.code != 2 {
			t.Fatalf("a refusal after the draw exited %d, want 2", refusal.code)
		}
		if len(*keys) != 2 {
			t.Fatalf("%d keys drawn, want 2", len(*keys))
		}
		sameSnapshot(t, "the working directory", beforeWork, snapshot(t, work))
		if left := entries(t, tmp); len(left) != 0 {
			t.Errorf("the run left %q in the temporary directory", left)
		}
		after := wholeSnapshot(t, repo)
		for name, e := range after {
			_, old := before[name]
			if !old && e.mode.IsRegular() && !strings.HasPrefix(name, filepath.Join("captures", "sanitized")) {
				t.Errorf("the run left %s in the roost beyond its output", name)
			}
		}
		all := map[string][]byte{"(stdout)": []byte(r.stdout), "(stderr)": []byte(r.stderr),
			"(refusal)": []byte(refusal.text())}
		for name, e := range after {
			all[name], all["(name) "+name] = []byte(e.data), []byte(name)
		}
		for _, k := range *keys {
			for _, form := range keyForms(k) {
				for name, data := range all {
					if bytes.Contains(data, []byte(form)) || bytes.Contains(bytes.ToLower(data), bytes.ToLower([]byte(form))) {
						t.Errorf("the drawn key is in %s", name)
					}
				}
			}
		}
		if _, err := os.Lstat(filepath.Join(repo, "captures", "sanitized", "capture")); err != nil {
			t.Errorf("the output is not in the roost: %v", err)
		}
	})

	t.Run("record sanitize with no key draws one key and writes it nowhere", func(t *testing.T) {
		keys := drawn(t)
		tin, _ := tracePlanted(t, hostAuthority)
		out, r := unkeyedPair(t, tin, []string{partTrace, partMetrics}, "--keep-logs")
		if len(*keys) != 1 {
			t.Fatalf("%d keys drawn, want 1", len(*keys))
		}
		all := files(t, out)
		all["(stdout)"], all["(stderr)"] = []byte(r.stdout), []byte(r.stderr)
		for _, form := range keyForms((*keys)[0]) {
			for name, data := range all {
				if bytes.Contains(bytes.ToLower(data), bytes.ToLower([]byte(form))) {
					t.Errorf("the drawn key is in %s", name)
				}
			}
		}
	})
}
