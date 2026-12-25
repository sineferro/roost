// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "embed"
)

// lanPrint is a whole lan print as ipmitool writes it.
//
//go:embed testdata/lan-print
var lanPrint string

// The report of a run on IPMI dumps tells of each text that a maker or a site wrote and that came through, and of nothing that
// ipmitool says of any machine.
func TestIPMIKept(t *testing.T) {
	t.Parallel()
	in := ipmiDir(t, map[string]string{
		"fru": "FRU Device Description : Builtin FRU Device (ID 0)\n Chassis Type          : Rack Mount Chassis\n" +
			" Chassis Serial        : RVB0001X\n Board Mfg Date        : Thu Jan  1 10:00:00 2026\n" +
			" Product Manufacturer  : Rvmaker\n Product Name          : RV-900 of Rvteam\n Product Version       : RVA1\n" +
			" Product Asset Tag     : R12\n Product Extra         : rvextra beside RVB0001X\n row B of hall 9\n\n",
		"sdr": "Inlet Temp       | 23 degrees C      | ok\nRvpump 3         | 12240 RPM         | ok\n" +
			"Rvvolt           | 11.98 Volts       | ok\nSensor of RVB0001X unread\n",
		"sel":       "   1 | 01/02/2026 | 10:00:00 | Rvpump 3 #0x31 | rvperson opened RVB0001X | Asserted\n",
		"lan-print": lanPrint,
		"mc-info": "Device ID                 : 32\nManufacturer Name         : Unknown (0x1234)\n" +
			"Additional Device Support :\n    Sensor Device\n    SDR Repository Device\n" +
			"Aux Firmware Rev Info     : \n    0x1f\n    0x00\n",
	})
	out, r := sanitized(t, in, testKey)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	_, serial, _ := strings.Cut(string(readFile(t, filepath.Join(out, "fru"))), "Chassis Serial        : ")
	serial, _, _ = strings.Cut(serial, "\n")
	var got []string
	for _, k := range reportOf(t, out).Kept {
		got = append(got, k.File+" "+k.Field+": "+k.Text)
	}
	want := []string{"fru FRU Device Description: Builtin FRU Device (ID 0)", "fru Product Manufacturer: Rvmaker",
		"fru Product Name: RV-900 of Rvteam", "fru Product Version: RVA1", "fru Product Asset Tag: R12",
		"fru Product Extra: row B of hall 9", "sdr sensor: Rvpump 3", "sdr sensor: Rvvolt",
		"sdr line: Sensor of " + serial + " unread", "sel sensor: Rvpump 3 #0x31",
		"sel event: rvperson opened " + serial}
	if !slices.Equal(got, want) {
		t.Errorf("the report keeps\n%q\nwant\n%q", got, want)
	}
}
