// SPDX-License-Identifier: BSD-3-Clause

package identity_test

import (
	"crypto/ed25519"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/identity"
)

// planted is a certificate of an invented BMC, which signs itself where by is its own name.
func planted(t *testing.T, by string) string {
	t.Helper()
	own := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	start := time.Date(2021, 2, 3, 4, 5, 6, 0, time.UTC)
	c := &x509.Certificate{SerialNumber: big.NewInt(77123456), NotBefore: start, NotAfter: start.AddDate(10, 0, 0),
		Subject:  pkix.Name{CommonName: "rvbmc07.lab.example", Organization: []string{"Planted"}, Country: []string{"IS"}},
		DNSNames: []string{"rvbmc07.lab.example", "rvbmc07"}, IPAddresses: []net.IP{{10, 9, 8, 7}, net.ParseIP("fd00::7")}}
	parent := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: by}}
	der, err := x509.CreateCertificate(nil, c, parent, own.Public(), own)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// A certificate that was drawn is made again of its own names alone, and with others it is another one, which goes back.
func TestReissued(t *testing.T) {
	for name, by := range map[string]string{"signed by itself": "rvbmc07.lab.example", "signed by another": "Planted CA"} {
		t.Run(name, func(t *testing.T) {
			drawn, err := identity.Pseudonyms([]byte("a key of tests"), []identity.Original{{Class: identity.Cert,
				Value: planted(t, by)}}, identity.Options{})
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]string{}
			same, err := identity.Reissued(drawn[0], func(member, v string) string { seen[member] = v; return v })
			if err != nil || same != drawn[0] {
				t.Fatalf("it is not made again (%v)", err)
			}
			host, _, _ := strings.Cut(seen["Subject/CommonName"], ".")
			swap := func(a, b string) func(string, string) string {
				return func(_, v string) string { return strings.ReplaceAll(v, a, b) }
			}
			other, err := identity.Reissued(same, swap(host, "alpha"))
			if err != nil || other == same {
				t.Fatalf("with another name it is the same (%v)", err)
			}
			block, _ := pem.Decode([]byte(other))
			c, err := x509.ParseCertificate(block.Bytes)
			if err != nil || !strings.HasPrefix(c.Subject.CommonName, "alpha.") || !strings.HasPrefix(c.DNSNames[0], "alpha.") {
				t.Errorf("its names are %q and %q (%v)", c.Subject, c.DNSNames, err)
			}
			if back, err := identity.Reissued(other, swap("alpha", host)); err != nil || back != same {
				t.Errorf("it does not go back (%v)", err)
			}
		})
	}
}
