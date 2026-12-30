// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"os"
	"path/filepath"
	"testing"
)

// A roost that cannot be made whole leaves nothing of itself, whichever part fails.
func TestFillTakesBackWhatItMade(t *testing.T) {
	for _, there := range []string{".gitignore", families, platforms, marker} {
		t.Run(there, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, there), []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if err := fill(root); err == nil {
				t.Fatal("fill wrote over what was there")
			}
			held, err := os.ReadDir(dir)
			if err != nil || len(held) != 1 || held[0].Name() != there {
				t.Errorf("fill left %v, %v; want %s alone", held, err, there)
			}
		})
	}
}
