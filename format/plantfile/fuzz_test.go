// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/testing/testkit"
)

// FuzzRead reads whatever it is given: it is refused in the words for that, or it comes to a plant that JSON can carry.
func FuzzRead(f *testing.F) {
	f.Add([]byte(full))
	f.Add([]byte(managed))
	files, _ := filepath.Glob("../../testing/roost/plants/*.yaml")
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := readPlant(string(data))
		if err != nil {
			if !errors.Is(err, plantfile.ErrInvalid) && !testkit.YAMLRefused(err.Error()) {
				t.Fatalf("a refusal outside the vocabulary: %q", err)
			}
			return
		}
		if _, err := json.Marshal(p); err != nil {
			t.Fatal(err)
		}
		for _, filled := range p.Filled {
			if strings.HasPrefix(filled.Place, "/") || filled.Place == "" {
				t.Fatalf("a place %q", filled.Place)
			}
		}
	})
}
