// SPDX-License-Identifier: BSD-3-Clause

package statekey_test

import (
	"errors"
	"testing"

	"github.com/sineferro/libhootl/hwid"

	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/platform/statekey/statekeytest"
)

func TestFits(t *testing.T) {
	for _, c := range statekeytest.Numbers {
		if err := c.Kind.Fits(c.Was, c.Text); !errors.Is(err, c.Err) || (err == nil) != (c.Err == nil) {
			t.Errorf("%s: %q in place of %q is %v, want %v", c.Name, c.Text, c.Was, err, c.Err)
		}
	}
}

func TestSame(t *testing.T) {
	const mac, guid, uuid = "02:00:5E:00:71:01", "02005e0300007201", "2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b"
	for _, c := range []struct {
		name string
		kind statekey.NumberKind
		a, b string
		want bool
	}{
		{"two notations", statekey.MACKind, mac, "0200.5e00.7101", true},
		{"another number", statekey.MACKind, mac, "02:00:5E:00:71:02", false},
		{"other words around it", statekey.MACKind, "eth0 " + mac, "02-00-5e-00-71-01 up", true},
		{"a number and none", statekey.MACKind, mac, "N/A", false},
		{"no number, with white space around it", statekey.MACKind, "N/A", " N/A\t", true},
		{"no number in either, and two texts", statekey.MACKind, "N/A", "none", false},
		{"nothing, and a blank", statekey.MACKind, "", " ", true},
		{"a placeholder in two notations", statekey.MACKind, "00:00:00:00:00:00", "00-00-00-00-00-00", false},
		{"two numbers, which are not one, in two notations", statekey.MACKind, mac + " " + mac, "02005e007101 " + mac, false},
		{"a number of another kind in two notations", statekey.MACKind, guid, "0x" + guid, false},
		{"a port's GUID", statekey.PortGUIDKind, guid, "0x02005E0300007201", true},
		{"a card's GUID", statekey.NodeGUIDKind, guid, "0200:5e03:0000:7201", true},
		{"a UUID", statekey.UUIDKind, "{" + uuid + "}", "2B0C7A516D3E4F829A17C45E08D1F36B", true},
		{"a serial number with spaces around it", statekey.SerialKind, " SN-71 ", "SN-71", true},
		{"a serial number with other white space around it", statekey.SerialKind, "SN-71\r\n", "\tSN-71", true},
		{"a serial number with a space in it", statekey.SerialKind, "SN 71", "SN71", false},
		{"a serial number in another case", statekey.SerialKind, "SN-71", "sn-71", false},
		{"a serial number that looks like an address, in two notations", statekey.SerialKind, mac, "02005e007101", false},
		{"a part number", statekey.PartNumberKind, "M-71  ", "M-71", true},
	} {
		if there, back := c.kind.Same(c.a, c.b), c.kind.Same(c.b, c.a); there != c.want || back != c.want {
			t.Errorf("%s: %q and %q are one: %v, and in the other order %v, want %v", c.name, c.a, c.b, there, back, c.want)
		}
	}
}

func TestDigits(t *testing.T) {
	for kind, want := range map[statekey.NumberKind]int{statekey.NoNumber: 0, statekey.SerialKind: 0, statekey.PartNumberKind: 0,
		statekey.UUIDKind: 32, statekey.NodeGUIDKind: 16, statekey.PortGUIDKind: 16, statekey.MACKind: 12} {
		if got := kind.Digits(); got != want {
			t.Errorf("a number of kind %d has %d digits, want %d", kind, got, want)
		}
	}
}

// With nothing around the last one, what fits is a number that hwid reads whole, and it goes on fitting in its own place. A text
// has the same number as itself, and as another in either order.
func FuzzFits(f *testing.F) {
	for _, c := range statekeytest.Numbers {
		f.Add(uint8(c.Kind), c.Was, c.Text)
	}
	f.Fuzz(func(t *testing.T, kind uint8, was, text string) {
		k := statekey.NumberKind(kind % uint8(statekey.MACKind+1))
		k.Fits(was, text)
		if !k.Same(text, text) || k.Same(was, text) != k.Same(text, was) {
			t.Fatalf("%q is not the same as itself, or as %q in one order alone", text, was)
		}
		if k.Digits() == 0 {
			return
		}
		err := k.Fits("", text)
		if whole := len(hwid.Read(text)) == k.Digits(); whole == errors.Is(err, statekey.ErrNumber) {
			t.Fatalf("%q is %v", text, err)
		}
		if again := k.Fits(text, text); err == nil && again != nil {
			t.Fatalf("%q fits, and in its own place is %v", text, again)
		}
	})
}
