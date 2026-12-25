// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"encoding/hex"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

var update = flag.Bool("update", false, "write the wanted outputs")

// planted is every identifier of the files in testdata/in, each invented. A shape is given by its digits.
var planted = struct{ words, numbers []string }{
	words: []string{"EXNIC00001234", "EXNICMFG0001", "NIC-ASSET-0093", "marble", "cluster.example.net", "ZX81-00417-QK",
		"QB7Y2231904", "RACK-0417", "8A3F11C2", "22/31", "00417A", "EXPOWER0000077", "NODE-A-7731", "EXDRIVE0000417",
		"tenant", "7c1e55d0", "storage-lan", "row 9", "172.31.7", "10.20.30.41", "A12\n"},
	numbers: []string{"a1b2c3", "d4e5f6", "071829", "5001438012345678", "6f1d2c3b4a5946879786a5b4c3d2e1f0",
		"3b2c1d6f594a87469786a5b4c3d2e1f0", "11aa22bb33cc44dd95ee66ff77008811", "9f8e7d6c5b4a4938827160f5e4d3c2b1",
		"7766554433224110", "0a1b2c3d4e5f4061", "2f3e4d5c6b7a4899"},
}

var testKey = []byte("an in-band test key of 32 bytes!")

func fixture(t testing.TB, dir string, tool Tool) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", dir, string(tool)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtures(t testing.TB) map[Tool][]byte {
	files := map[Tool][]byte{}
	for _, tool := range Tools {
		files[tool] = fixture(t, "in", tool)
	}
	return files
}

// sanitized is each file as a run writes it.
func sanitized(t testing.TB, files map[Tool][]byte) map[Tool]*Result {
	t.Helper()
	return drawnWith(t, files, identity.Options{})
}

func drawnWith(t testing.TB, files map[Tool][]byte, opts identity.Options) map[Tool]*Result {
	t.Helper()
	c := &Collector{Placeholder: listed}
	for _, tool := range Tools {
		if data, ok := files[tool]; ok {
			if err := c.Add(tool, data); err != nil {
				t.Fatal(tool, err)
			}
		}
	}
	list := c.Originals()
	drawn, err := identity.Pseudonyms(testKey, list, opts)
	if err != nil {
		t.Fatal(err)
	}
	Mark(testKey, list, drawn)
	w := NewWriter(list, drawn, listed)
	out := map[Tool]*Result{}
	for tool, data := range files {
		if out[tool], err = w.Write(tool, data); err != nil {
			t.Fatal(tool, err)
		}
	}
	return out
}

func listed(v string) bool { return slices.Contains([]string{"N/A", "Default string"}, v) }

// survives is the first planted identifier that a text holds, in any case, and with any mark or none between its digits.
func survives(out []byte) string {
	low := strings.ToLower(string(out))
	for _, w := range planted.words {
		if strings.Contains(low, strings.ToLower(w)) || strings.Contains(low, hex.EncodeToString([]byte(w))) {
			return w
		}
	}
	bare := strings.NewReplacer(":", "", "-", "", ".", "", "_", "", " ", "").Replace(low)
	for _, n := range planted.numbers {
		if strings.Contains(bare, n) {
			return n
		}
	}
	return ""
}
