// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package strictjson_test

import (
	"errors"
	"os"
	"testing"

	"github.com/sineferro/roost/internal/strictjson"
	"github.com/sineferro/roost/testing/testkit"
)

// TestReplaceSyncs pins that Replace writes the whole new file to the disk while the name still has the old one, and
// that a disk that refuses leaves the old one alone.
func TestReplaceSyncs(t *testing.T) {
	t.Cleanup(func() { strictjson.OnSync(nil) })
	for name, refusal := range map[string]error{"synced": nil, "refused": errors.New("the disk refuses")} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			testkit.Must(t, err)
			t.Cleanup(func() { root.Close() })
			testkit.Must(t, root.WriteFile("journal", []byte("old"), 0o600))
			syncs := 0
			strictjson.OnSync(func(f *os.File) error {
				syncs++
				temp, err := root.ReadFile(strictjson.TempName("journal"))
				is, statErr := f.Stat()
				named, lstatErr := root.Lstat(strictjson.TempName("journal"))
				if err := errors.Join(err, statErr, lstatErr); err != nil || string(temp) != "new" || !os.SameFile(is, named) {
					t.Errorf("synced with %q in the new file (%v), want it whole", temp, err)
				}
				if data, err := root.ReadFile("journal"); err != nil || string(data) != "old" {
					t.Errorf("synced with %q (%v) under the name, want the old file", data, err)
				}
				return refusal
			})
			err = strictjson.Replace(root, "journal", []byte("new"))
			want := map[bool]string{true: "new", false: "old"}[refusal == nil]
			if data, _ := root.ReadFile("journal"); !errors.Is(err, refusal) || syncs != 1 || string(data) != want {
				t.Errorf("Replace = %v after %d syncs, leaving %q; want %v after one, and %q", err, syncs, data, refusal, want)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Errorf("%d files left (%v), want the one", len(entries), err)
			}
		})
	}
}
