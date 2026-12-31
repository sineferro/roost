// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"net/netip"
	"time"
)

// issued is a certificate of the names, addresses, dates and serial number of c, and of these alone, so that anyone makes the
// same one of the same. Its key is therefore known to all, and it vouches for nothing, as no certificate of a capture does.
func issued(c *x509.Certificate) (string, error) {
	h := sha256.New()
	for _, part := range [][]byte{c.RawSubject, c.RawIssuer, c.SerialNumber.Bytes(),
		[]byte(c.NotBefore.UTC().Format(time.RFC3339)), []byte(c.NotAfter.UTC().Format(time.RFC3339))} {
		h.Write(Message(string(part)))
	}
	for _, n := range c.DNSNames {
		h.Write(Message("dns", n))
	}
	for _, ip := range c.IPAddresses {
		h.Write(Message("ip", string(ip)))
	}
	seed := h.Sum(nil)
	own, by := ed25519.NewKeyFromSeed(seed), sha256.Sum256(seed)
	parent, signer := c, own
	if !bytes.Equal(c.RawIssuer, c.RawSubject) {
		signer = ed25519.NewKeyFromSeed(by[:])
		parent = &x509.Certificate{SerialNumber: big.NewInt(1), RawSubject: c.RawIssuer, NotBefore: c.NotBefore,
			NotAfter: c.NotAfter}
	}
	der, err := x509.CreateCertificate(nil, c, parent, own.Public(), signer)
	if err != nil {
		return "", errNotOfClass
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), nil
}

// Reissued is a certificate that Pseudonyms drew, as PEM text, with each name and address in it as other gives it, told the
// member that a Redfish Certificate has it under. With other names it is another certificate, and with the first ones it is the
// first again.
func Reissued(text string, other func(member, value string) string) (string, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return "", errNotOfClass
	}
	was, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", errNotOfClass
	}
	tpl := &x509.Certificate{SerialNumber: was.SerialNumber, NotBefore: was.NotBefore, NotAfter: was.NotAfter}
	named := func(raw []byte, whose string) ([]byte, error) {
		var seq pkix.RDNSequence
		if _, err := asn1.Unmarshal(raw, &seq); err != nil {
			return nil, errNotOfClass
		}
		for _, rdn := range seq {
			for i, atv := range rdn {
				if s, ok := atv.Value.(string); ok {
					rdn[i].Value = other(whose+"/"+attributes[atv.Type.String()], s)
				}
			}
		}
		return asn1.Marshal(seq)
	}
	if tpl.RawSubject, err = named(was.RawSubject, "Subject"); err != nil {
		return "", err
	}
	if tpl.RawIssuer, err = named(was.RawIssuer, "Issuer"); err != nil {
		return "", err
	}
	for _, n := range was.DNSNames {
		tpl.DNSNames = append(tpl.DNSNames, other("AlternativeNames", n))
	}
	for _, ip := range was.IPAddresses {
		a, err := netip.ParseAddr(other("AlternativeNames", ip.String()))
		if err != nil {
			return "", errNotOfClass
		}
		tpl.IPAddresses = append(tpl.IPAddresses, a.AsSlice())
	}
	return issued(tpl)
}

var attributes = map[string]string{"2.5.4.3": "CommonName", "2.5.4.10": "Organization", "2.5.4.11": "OrganizationalUnit",
	"2.5.4.7": "City", "2.5.4.8": "State", "2.5.4.6": "Country", "1.2.840.113549.1.9.1": "Email"}
