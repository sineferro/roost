// SPDX-License-Identifier: BSD-3-Clause

package ipmi

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

// The suites of the specification's table, and their records.
var suites = map[uint8]struct {
	suite  Suite
	record string
}{
	0:  {Suite{0, AuthenticationNone, IntegrityNone, ConfidentialityNone}, "c000 00 40 80"},
	1:  {Suite{1, AuthenticationHMACSHA1, IntegrityNone, ConfidentialityNone}, "c001 01 40 80"},
	2:  {Suite{2, AuthenticationHMACSHA1, IntegrityHMACSHA1, ConfidentialityNone}, "c002 01 41 80"},
	3:  {Suite{3, AuthenticationHMACSHA1, IntegrityHMACSHA1, ConfidentialityAESCBC128}, "c003 01 41 81"},
	4:  {Suite{4, AuthenticationHMACSHA1, IntegrityHMACSHA1, ConfidentialityXRC4128}, "c004 01 41 82"},
	5:  {Suite{5, AuthenticationHMACSHA1, IntegrityHMACSHA1, ConfidentialityXRC440}, "c005 01 41 83"},
	6:  {Suite{6, AuthenticationHMACMD5, IntegrityNone, ConfidentialityNone}, "c006 02 40 80"},
	7:  {Suite{7, AuthenticationHMACMD5, IntegrityHMACMD5, ConfidentialityNone}, "c007 02 42 80"},
	8:  {Suite{8, AuthenticationHMACMD5, IntegrityHMACMD5, ConfidentialityAESCBC128}, "c008 02 42 81"},
	9:  {Suite{9, AuthenticationHMACMD5, IntegrityHMACMD5, ConfidentialityXRC4128}, "c009 02 42 82"},
	10: {Suite{10, AuthenticationHMACMD5, IntegrityHMACMD5, ConfidentialityXRC440}, "c00a 02 42 83"},
	11: {Suite{11, AuthenticationHMACMD5, IntegrityMD5, ConfidentialityNone}, "c00b 02 43 80"},
	12: {Suite{12, AuthenticationHMACMD5, IntegrityMD5, ConfidentialityAESCBC128}, "c00c 02 43 81"},
	13: {Suite{13, AuthenticationHMACMD5, IntegrityMD5, ConfidentialityXRC4128}, "c00d 02 43 82"},
	14: {Suite{14, AuthenticationHMACMD5, IntegrityMD5, ConfidentialityXRC440}, "c00e 02 43 83"},
	15: {Suite{15, AuthenticationHMACSHA256, IntegrityNone, ConfidentialityNone}, "c00f 03 40 80"},
	16: {Suite{16, AuthenticationHMACSHA256, IntegrityHMACSHA256, ConfidentialityNone}, "c010 03 44 80"},
	17: {Suite{17, AuthenticationHMACSHA256, IntegrityHMACSHA256, ConfidentialityAESCBC128}, "c011 03 44 81"},
	18: {Suite{18, AuthenticationHMACSHA256, IntegrityHMACSHA256, ConfidentialityXRC4128}, "c012 03 44 82"},
	19: {Suite{19, AuthenticationHMACSHA256, IntegrityHMACSHA256, ConfidentialityXRC440}, "c013 03 44 83"},
}

// fromHex is the bytes that s spells in hexadecimal, spaces aside.
func fromHex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

func TestSuites(t *testing.T) {
	for i := range 0x100 {
		id := uint8(i)
		want, defined := suites[id]
		if got, ok := LookupSuite(id); ok != defined || got != want.suite {
			t.Errorf("suite %d is %+v, %v, want %+v, %v", id, got, ok, want.suite, defined)
		}
		if !defined {
			continue
		}
		before := []byte{0xaa}
		if got, record := want.suite.AppendRecord(before), fromHex("aa"+want.record); !bytes.Equal(got, record) {
			t.Errorf("suite %d is listed as %x, want %x", id, got, record)
		}
	}
}
