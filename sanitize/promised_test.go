// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/internal/rules"
)

// shown is what a report shows of the texts of p.
func shown(p *passing) []passedText {
	list, _ := p.kept()
	return list
}

// met are the texts that p holds, in the order that it met them.
func met(p *passing) []passedText {
	var out []passedText
	for _, h := range p.held {
		out = append(out, h.passedText)
	}
	return out
}

// keptBy are the texts that the scan of a body under base's rules tells of.
func keptBy(t *testing.T, body string) []string {
	t.Helper()
	p := newPassing()
	s, err := newScanner(scanOptions{passed: p})
	if err != nil {
		t.Fatal(err)
	}
	base := baseRules(t)
	if err := (&jsonScan{s: s, file: "bodies/1.json", body: true, set: base, cred: base}).run([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.result(nil); len(f) > 0 {
		t.Errorf("%s: findings %+v", body, f)
	}
	var out []string
	for _, k := range met(p) {
		out = append(out, k.Text)
	}
	return out
}

func TestKeptMembersTell(t *testing.T) {
	for member, values := range map[string][]string{
		"FirmwareVersion": {"2.14.0 (jenkins@build-k7.example.net)", "1.2.0-rvbuilder", "RVB7K2Q9M4X",
			"node12-2.0", "rack 7", "2.0-build-m3x8r4",
			"AST448000123", "1.02.03 (build gpu-build7.dom-0a1b2c3d.invalid)", "1.02 USER-0a1b2c3d", "host-0a1b2c3d GPU 1"},
		"SparePartNumber": {"10.77.3.11", "at 10.77.3.11"},
		"PartNumber":      {"PN-AST00448213", "3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70", "Rv4!x#2", "RVPERSON"},
		"Model":           {"RV-900 node gpu-t5k8m2", "Rvtown 10"}, "MenuPath": {"at rvtown"},
		"SoftwareId": {"site-rvtown-77"},
		"Hash":       {"user rvperson", "RV9K3QX7M2PLL"}, "Thumbprint": {"0e:11:22:a3:44:55"},
	} {
		for _, v := range values {
			if got := keptBy(t, `{"`+member+`": "`+v+`"}`); !slices.Equal(got, []string{v}) {
				t.Errorf("%s %q is told as %q", member, v, got)
			}
		}
	}
	for member, values := range map[string][]string{
		"FirmwareVersion": {"2.14.0", "V12 v3.40 (05/06/2021)", "12.00.34.00.05", "1.20.30.00", "RVC1234Q", "2.14.0-rc4-dirty",
			"2.14.0-dev-1234-g1a2bcdef", "RVX-12.34-5-rc67", "BMC 1.23.45", "20230101",
			"host-0a1b2c3d.dom-0a1b2c3d.invalid", "user-0a1b2c3d@dom-0a1b2c3d.invalid", "1.0.0+20230101", "v2.0 build 114",
			"Enabled"},
		"PartNumber": {"RV123B4L56DE7-FGH", "123-45678-9012-345", "R12345-C67",
			"RVABCDE1F2GHI-3JK4LMNOP", "RVX123456B-CDEF"},
		"Model":           {"Fan 3", "RV-900", "3500RX", "USBv2"},
		"SoftwareId":      {"77fa9abd-0359-4d32-bd60-28f4e78f784b", "RV-BIOS"},
		"SignatureString": {"MIIC5zCCAc+gAwIBAgIUQ7d9Rm3kXb1Tq0Zs5yYw"},
		"Hash": {"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
			"SHA256:9F86D081884C7D659A2FEAA0C55AD015"},
		"UefiSignatureOwner": {"77fa9abd-0359-4d32-bd60-28f4e78f784b"},
	} {
		for _, v := range values {
			if got := keptBy(t, `{"`+member+`": "`+v+`"}`); len(got) > 0 {
				t.Errorf("%s %q is told of", member, v)
			}
		}
	}
	if got := keptBy(t, `{"PartNumber": ["RV900-A1", "Rvtown hall"]}`); !slices.Equal(got, []string{"Rvtown hall"}) {
		t.Errorf("in an array %q is told", got)
	}
	if got := keptBy(t, `{"SKU": "123-45678-9012-345", "PartNumber": "123-45678-9012-345"}`); len(got) > 0 {
		t.Errorf("a SKU that is plainly a part number is told as %q", got)
	}
	const inside = `{"@odata.type": "#SoftwareInventory.v1_9_0.SoftwareInventory", "AdditionalVersions": ` +
		`{"Kernel": "5.15.0 (rvbuilder@rvhost)", "Microcode": "0x2b000461"}, ` +
		`"Oem": {"Rv": {"Doc": "{\"PartNumber\": \"Rvtown hall\", \"BiosVersion\": \"2.0\"}"}}}`
	if got := keptBy(t, inside); !slices.Equal(got, []string{"5.15.0 (rvbuilder@rvhost)", "Rvtown hall"}) {
		t.Errorf("inside an object and a document %q is told", got)
	}
	if !rules.Ordinary("RVX_GPU_SXM_1") || rules.Ordinary("rvtown_1") {
		t.Error("a short word is a kind's and a long one is not")
	}
}
