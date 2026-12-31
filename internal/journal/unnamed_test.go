// SPDX-License-Identifier: BSD-3-Clause

package journal_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/internal/journal"
)

// TestUnnamedLogins pins that the count of logins with no answer is kept, that a journal without it reads as none, and that
// one below zero is refused.
func TestUnnamedLogins(t *testing.T) {
	const member = `,"unnamedLogins":2`
	dir, j := newDir(t), sampleJournal()
	j.UnnamedLogins = 2
	if err := journal.Write(dir, j); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "journal")
	text, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(text, []byte(member)) {
		t.Fatalf("the journal is %s (%v), want it to hold %s", text, err, member)
	}
	for in, want := range map[string]int{member: 2, "": 0, `,"unnamedLogins":-1`: -1} {
		if err := os.WriteFile(path, bytes.Replace(text, []byte(member), []byte(in), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := journal.Read(dir)
		if refused := want < 0; refused != (err != nil) || !refused && got.UnnamedLogins != want {
			t.Errorf("with %q it reads %d (%v), want %d, or refused below zero", in, got.UnnamedLogins, err, want)
		}
	}
}
