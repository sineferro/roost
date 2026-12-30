// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The texts that are told to have been kept: each once, those that hold a word of no tool's alone.
func TestKept(t *testing.T) {
	t.Parallel()
	kept := func(in string) []Kept { return sanitized(t, map[Tool][]byte{DMIDecode: []byte(in)})[DMIDecode].Kept }
	in := "System Information\n\tFamily: lonely 0x10\n\tStatus: Populated, Enabled\n\tSize: 64 GB\n\tSerial Number: EX000077\n" +
		"\tName: EX000077\n\tFamily: lonely 0x10\n\tInstallable Languages: 1\n\t\tlonely\n"
	want := []Kept{{"family", "lonely 0x10", 11, 2}, {"installable languages items", "lonely", 6, 1}}
	if got := kept(in); !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	for _, c := range []struct {
		line string
		told bool
	}{
		{"Version: 88429173", true}, {"Family: gpu-cluster-4-node-12", true}, {"Family: Rack B", true},
		{"SKU Number: 0x4471", true},
		{"SKU Number: 0000001W", true}, {"Product Name: Default", true}, {"Family: Not Specified", false},
		{"Type: 88 429 173", true}, {"Type: Serial 1", true}, {"Type: Serial", false}, {"Type: 3 Slot", false},
		{"Type: 0X4471", true}, {"Type: 0x4471", false}, {"Product Name: R750\n\t\tZone 12 Bay 4", true},
		{"Features:\n\t\tBoard 2", false}, {"Speed: 4800 MT/s", false}, {"Size: 65536 MB", false},
		{"Chassis Handle: 0x0012", false},
	} {
		if got := kept("System Information\n\t" + c.line + "\n"); (len(got) > 0) != c.told {
			t.Errorf("%s: %+v, want it told: %t", c.line, got, c.told)
		}
	}
	// A power supply's name is a maker's text, though the names of sysfs are held to their forms.
	if got := kept("System Power Supply\n\tName: EXPOWER lonely\n"); len(got) != 1 || got[0].Field != "name" {
		t.Errorf("a power supply's name: %+v", got)
	}
	for in, want := range map[string]int{"\tDeviceName: Zone 12 Bay 4\n": 1, "\tPhysical Slot: 12-204-33-7\n": 0,
		"\tPhysical Slot: 12-4\n": 2,
		"\tCapabilities: [40] Vital Product Data\n\t\tRead-only fields:\n\t\t\t[PN] Part number: 0000001B\n": 1,
	} {
		r := sanitized(t, map[Tool][]byte{LSPCI: []byte("00:01.0 Bridge\n" + in)})[LSPCI]
		if len(r.Kept) != want || want == 0 && strings.Contains(string(r.Data), "204") {
			t.Errorf("%q: %+v, want %d", r.Data, r.Kept, want)
		}
	}
	// The lines that lspci makes of registers are held to a form, and one in another is any text.
	for in, told := range map[string]bool{
		"\tControl: I/O- Mem+ BusMaster+ SpecCycle- MemWINV- VGASnoop- ParErr- Stepping- SERR+ FastB2B- DisINTx+ ": false,
		"\tStatus: Cap+ 66MHz- UDF- FastB2B- ParErr- DEVSEL=fast >TAbort- <TAbort- <MAbort- >SERR- <PERR- INTx-":   false,
		"\tSecondary status: 66MHz- FastB2B- ParErr- DEVSEL=fast >TAbort- <TAbort- <MAbort- <SERR- <PERR-":         false,
		"\tBridgeCtl: Parity+ SERR+ NoISA- VGA- VGA16+ MAbort- >Reset- FastB2B-":                                   false,
		"\tBus: primary=00, secondary=3a, subordinate=ff, sec-latency=0":                                           false,
		"\tInterrupt: pin A routed to IRQ 1023":                                                                    false,
		"\tLatency: 0, Cache Line Size: 64 bytes":                                                                  false,
		"\tLatency: 64 (250ns min, 63750ns max), Cache Line Size: 64 bytes":                                        false,
		"\tControl: I/O- lonely+": true, "\tControl: lonely rack17": true, "\tStatus: Cap+ lonely": true,
		"\tSecondary status: lonely": true, "\tBridgeCtl: lonely": true, "\tInterrupt: pin A lonely": true,
		"\tBus: primary=00, secondary=01, lonely": true, "\tLatency: 0, lonely": true,
	} {
		r := sanitized(t, map[Tool][]byte{LSPCI: []byte("00:01.0 Bridge\n" + in + "\n")})[LSPCI]
		if (len(r.Kept) > 0) != told {
			t.Errorf("%q: %+v, want it told: %t", in, r.Kept, told)
		}
	}
	node := []byte(`{"id":"x","vendor":"0000001W","product":"switch"}`)
	if r := sanitized(t, map[Tool][]byte{LSHW: node})[LSHW]; len(r.Kept) != 2 {
		t.Errorf("%+v", r.Kept)
	}
	var many strings.Builder
	many.WriteString("System Information\n\tFamily: " + strings.Repeat("lonely ", 40) + "\n")
	for i := range maxKept + 5 {
		fmt.Fprintf(&many, "\tFamily: lonely %d\n", i)
	}
	got := kept(many.String())
	if len(got) != maxKept+1 || got[maxKept] != (Kept{Count: 6}) || len(got[0].Text) != 279 || got[0].Length != 279 {
		t.Errorf("%d texts, the first %+v and the last %+v", len(got), got[0], got[len(got)-1])
	}
	long := strings.Repeat("lonely ", maxKeptBytes/7-3) + "end" // the next is past the bytes, and a short one is not
	got = kept("System Information\n\tFamily: " + long + "\n\tFamily: other " + long + "\n\tFamily: at last\n")
	if len(got) != 3 || got[0].Text != long || got[1] != (Kept{Count: 1}) || got[2].Text != "at last" {
		t.Errorf("%d texts, want the long one, the count of one and the last", len(got))
	}
}
