// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sineferro/libhootl/redact/credential"
)

// TestJournalConfirmsNoGuess pins that a journal's digests hold a length and a MAC and nothing else, a token's padded
// and unpadded base64 among them, whose rolling hashes once let a guess at the password be confirmed from the
// journal alone; and that the MACs are the forms' under the run's key.
func TestJournalConfirmsNoGuess(t *testing.T) {
	const token = "tokGuessPad7f3a0Q" // 17 bytes: its base64 is padded
	dir := killRun(t, killable(t, scriptedRoot(t, rootLinking(), issuing("7", token)...)), "journal", 2)
	raw, err := os.ReadFile(filepath.Join(dir, "journal"))
	if err != nil {
		t.Fatal(err)
	}
	var fields struct {
		ScrubSalt string                         `json:"scrubSalt"`
		Secrets   [][]map[string]json.RawMessage `json:"secrets"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields.Secrets) != 1 {
		t.Fatalf("the journal holds %d tokens (%v)", len(fields.Secrets), err)
	}
	salt, err := hex.DecodeString(fields.ScrubSalt)
	if err != nil {
		t.Fatal(err)
	}
	var ds []credential.Digest
	for _, d := range fields.Secrets[0] {
		if keys := slices.Sorted(maps.Keys(d)); !slices.Equal(keys, []string{"len", "mac"}) {
			t.Fatalf("a digest holds %v, want len and mac alone", keys)
		}
		var v struct {
			Len int    `json:"len"`
			MAC string `json:"mac"`
		}
		if err := json.Unmarshal(must(json.Marshal(d)), &v); err != nil {
			t.Fatal(err)
		}
		mac, _ := hex.DecodeString(v.MAC)
		ds = append(ds, credential.Digest{Len: v.Len, MAC: [16]byte(mac)})
	}
	if key := credential.NewKey(password, salt); len(ds) != 1 || !key.Matches(ds[0], token) {
		t.Errorf("the digests %v are not the token's alone, under the run's key", ds)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
