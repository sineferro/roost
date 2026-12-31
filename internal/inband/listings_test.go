// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/libhootl/pcie/pci"
	"go.yaml.in/yaml/v3"
)

// What is written of a computer's PCI functions can still be read for its layout.
func TestListingsAreRead(t *testing.T) {
	var listings []*pci.Listing
	for _, name := range []string{"lspci-vvv", "sys-devices"} {
		f, err := os.Open(filepath.Join("testdata", "want", name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		l, err := pci.Read(f)
		if err != nil {
			t.Fatal(err)
		}
		listings = append(listings, l)
	}
	functions, err := pci.Join(listings...)
	if err != nil {
		t.Fatal(err)
	}
	const want = `address: "0000:01:00.0"
parent: "0000:00:01.0"
id: 1234:7000
class: "020000"
subsystem: 1234:7001
revision: "02"
`
	if got, err := yaml.Marshal(functions[1]); err != nil || string(got) != want {
		t.Errorf("%v, got\n%s\nwant\n%s", err, got, want)
	}
}
