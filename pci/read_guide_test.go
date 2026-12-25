// SPDX-License-Identifier: BSD-3-Clause

package pci_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The guide's own commands list a computer whose directories hold what sysfs has, and Read takes what they print.
func TestGuideLists(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "docs", "guides", "characterize.md"))
	if err != nil {
		t.Fatal(err)
	}
	const devices = "cd /sys/bus/pci/devices\n"
	_, script, found := strings.Cut(string(guide), "```\n"+devices)
	script, _, closed := strings.Cut(script, "```\n")
	if !found || !closed {
		t.Fatal("the guide has no commands in the directory of the devices")
	}
	dir := t.TempDir()
	port := filepath.Join(dir, "pci0000:00", "0000:00:01.0")
	card := filepath.Join(port, "0000:60:00.0")
	for of, files := range map[string]map[string]string{
		port: {"vendor": "0xaaaa", "device": "0x0001", "class": "0x060400", "subsystem_vendor": "0x0000",
			"subsystem_device": "0x0000", "revision": "0x02", "numa_node": "-1", "current_link_speed": "8.0 GT/s PCIe",
			"current_link_width": "4", "max_link_speed": "16.0 GT/s PCIe", "max_link_width": "8", "secondary_bus_number": "96"},
		card: {"vendor": "0xbbbb", "device": "0x0002", "class": "0x020000", "subsystem_vendor": "0xbbbb",
			"subsystem_device": "0x0003", "revision": "0x00", "numa_node": "-1"},
	} {
		if err := os.MkdirAll(of, 0o750); err != nil {
			t.Fatal(err)
		}
		for name, value := range files {
			if err := os.WriteFile(filepath.Join(of, name), []byte(value+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	home, bus := t.TempDir(), t.TempDir()
	for _, of := range []string{port, card} {
		if err := os.Symlink(of, filepath.Join(bus, filepath.Base(of))); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-eu", "-c", script)
	cmd.Dir, cmd.Env = bus, append(os.Environ(), "HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var listings []string
	for _, name := range []string{"functions", "paths"} {
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Fatal(err)
		}
		listings = append(listings, string(data))
	}
	wantTold(t, join(t, listings...),
		"0000:00:01.0 root=0000:00 bus=60 id=aaaa:0001 class=060400 subsystem=0000:0000 revision=02 numa=none "+
			"link=8GT/sx|||| max=16GT/sx||||||||",
		"0000:60:00.0 parent=0000:00:01.0 id=bbbb:0002 class=020000 subsystem=bbbb:0003 revision=00 numa=none")
}
