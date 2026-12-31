// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"github.com/sineferro/libhootl/redact/replace"
	"slices"
	"strings"
	"testing"
)

func TestToldSerials(t *testing.T) {
	for text, want := range map[string][]string{
		"Drive S/N: RVB2K9Q7741 failed":                  {"RVB2K9Q7741"},
		"drive s/n RVB2K9Q7741 failed":                   {"RVB2K9Q7741"},
		"PSU inserted, serial=RV774120019, slot 2":       {"RV774120019"},
		"Serial Number: 7741200193":                      {"7741200193"},
		"serial no. = rvb2k9q":                           {"rvb2k9q"},
		"Serial #RVB2K9Q7741 replaced by SN:RVB2K9Q7742": {"RVB2K9Q7741", "RVB2K9Q7742"},
		`{"boardSerialNumber": "RVB2K9Q7741"}`:           {"RVB2K9Q7741"},
		"DIMM_SN = RVB-2K9Q-77":                          {"RVB-2K9Q-77"},
		"SN: RVB2K9":                                     {"RVB2K9"},
		"serial [RVB2K9Q7741]":                           {"RVB2K9Q7741"},
		"Serial Number.....: RVB2K9Q7741":                {"RVB2K9Q7741"},
		"Serial Number | RVB2K9Q7741":                    {"RVB2K9Q7741"},
		"Serial #: rvb2k9q7741":                          {"rvb2k9q7741"},
		"Serial Number (SN) RVB2K9Q7741":                 {"RVB2K9Q7741"},
		"Serial Number of PSU1: RVB2K9Q7741":             {"RVB2K9Q7741"},
		"SerNum: RVB2K9Q7741, Service Tag: 7RV2K93":      {"RVB2K9Q7741", "7RV2K93"},
		"<SerialNumber>RVB2K9Q7741</SerialNumber>":       {"RVB2K9Q7741"},
		`{\"SerialNumber\":\"RVB2K9Q7741\"} ok`:          {"RVB2K9Q7741"},

		"service tag 7RV2K93 is out of warranty": {"7RV2K93"},
		"The Service Tag 7RV2K93, bay 2":         {"7RV2K93"},

		"Serial over LAN started at 115200":           nil,
		"serial 7RV2K93 seen":                         nil, // too short with nothing but a blank
		"service tag 7rv2k93 seen":                    nil,
		"service tag 7RV2K9 seen":                     nil,
		"service tag 7741200 seen":                    nil,
		"service tag CHANGED by the operator":         nil,
		"serial: 115200n8, console=ttyS0,115200":      nil,
		"Serial number: not specified":                nil,
		"serial number changed":                       nil,
		"serial number of drive in bay 12A34 changed": nil,
		"SN: RVB29":                                      nil, // too short
		"serial... ab12cd34 done":                        nil,
		"serial port 1 enabled, Serial: COM1":            nil,
		"Serial Attached SCSI, serial 2025-01-02":        nil,
		"SNMP: 1234567, SNR 7741200, snapshot=RV7741200": nil,
		"SN74RVC1G08DBVR gate on the board":              nil,
		"SN: 000000000000, serial: NA":                   nil,
		"serial console version2 ready":                  nil,
		"serial: 10.20.30.40":                            nil,
		"serial: 02:00:00:aa:bb:cc":                      nil,
	} {
		if got := toldSerials(text); !slices.Equal(got, want) {
			t.Errorf("%q tells of %q, want %q", text, got, want)
		}
	}
}

// What a log says in the ordinary way is no credential, and stands as it is.
func TestToldPairsLeaveProse(t *testing.T) {
	for _, text := range []string{
		"Press the hot key: F12 to enter setup", "Key: Enabled", "Token: Unknown", "Password: changed by the operator",
		"password = <none>", "The password of user 3 was changed", "Secure Boot key: Present", "key 0x81: no sense",
		"Session token timeout=30", "PasswordLength=12", "Version: 4.10.25.37, Date: 2025-01-02T03:04:05Z",
		"Firmware 04.05.06 of 2025-01-02", "mac 02:00:00:aa:bb:cc", "Sense Key: Medium Error",
		"PasswordComplexity=Enabled", "Sense key: 0x05", "sense_key=0x0521", "Usage: login <user> <password> to begin",
		"password: <hidden>", "passwd[12345]: started", "Password(s) of user 3 changed", "key name: slot3", "Password length: 16",
		"password=(null)", "ipmitool -I lanplus -P <password>",
		"0000  52 56 42 32 4b 39 51 37  37 34 31 0d 0a", "id 7d4f5b1e-22c3-4a19-9b10-0f55a1c0de77",
	} {
		if got := (swept{text: text}).withoutPairs(); got.text != text || got.redacted != 0 {
			t.Errorf("%q became %q", text, got.text)
		}
	}
}

// A pair in the value of another is found, and a long value with many signs is not read again for each.
func TestPairsInsideValues(t *testing.T) {
	long := strings.Repeat("a=", 1<<18)
	if got := blankPairs("opts=" + long + "password=tall"); got != "opts="+long+"password="+redaction(4) {
		t.Errorf("became %d bytes ending %q", len(got), got[max(0, len(got)-40):])
	}
	if got := blankPairs(long + " key=tall"); got != long+" key="+redaction(4) {
		t.Errorf("became %d bytes ending %q", len(got), got[max(0, len(got)-40):])
	}
}

// The time that a line takes grows with its length, whatever names, quotes and brackets it opens over and over: at the square of
// these lengths each would take many minutes.
func TestPairsOfLongLines(t *testing.T) {
	for _, u := range []string{"a=", "passlength=", "password=,", `password="none `, `password="`,
		"password=[none ", "token=(", "password: the "} {
		t.Run(u, func(t *testing.T) {
			t.Parallel()
			text := "x y\n" + strings.Repeat(u, (1<<20)/len(u))
			blankPairs(text)
			textFields(text)
		})
	}
}

// Of a text swept already, the places after a redaction move with it, and those in it go.
func TestWithoutPairsMovesPlaces(t *testing.T) {
	r := swept{text: "password=rv-Pass-4471 at=192.0.2.7", found: []replace.Found{{Start: 9, End: 12}, {Start: 25, End: 34}},
		places: []leftover{{text: "Pass", at: 12}, {text: "192.0.2.7", at: 25}}}.withoutPairs()
	want := "password=" + redaction(12) + " at=192.0.2.7"
	at := len(want) - len("192.0.2.7")
	if len(r.places) != 1 || r.places[0].at != at {
		t.Errorf("originals are left at %+v, want one at %d", r.places, at)
	}
	if r.text != want || r.redacted != 1 || !slices.Equal(r.spans(), [][2]int{{at, len(want)}}) {
		t.Errorf("got %q, %d redacted, pseudonyms at %v; want %q and one at %d", r.text, r.redacted, r.spans(), want, at)
	}
}
