// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/hwid"
)

// Notations returns each form that value is written in for its class. A secret has its own alone, as the encoders that may spell
// it otherwise are for package credential of libhootl to know.
func Notations(c Class, value string) ([]string, error) {
	if value == "" {
		return nil, errors.New("identity: empty value")
	}
	if !c.Known() {
		return nil, errUnknownClass
	}
	if f := c.info().notations; f != nil {
		return f(value)
	}
	return []string{value}, nil
}

// errUnknownClass is the refusal of a class name no value has: it may come from a file, so it is not quoted.
var errUnknownClass = errors.New("identity: an unknown class")

// hexNotations is every notation of value, which has to be a number of so many digits in one of them, upper case then lower.
func hexNotations(c Class, value string, digits int) ([]string, error) {
	d := hwid.ReadAny(value)
	if len(d) != digits {
		return nil, fmt.Errorf("identity: not a %s", c)
	}
	return d.Notations(), nil
}

func certNotations(value string) ([]string, error) {
	block, rest := pem.Decode([]byte(value))
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 || !strings.HasPrefix(value, "-----BEGIN ") {
		return nil, errors.New("identity: not one PEM certificate")
	}
	// The parser's errors may quote a name the certificate holds.
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return nil, errNotOfClass
	}
	sum := sha256.Sum256(block.Bytes)
	bare := hex.EncodeToString(sum[:])
	pairs := make([]string, len(sum))
	for i := range pairs {
		pairs[i] = bare[2*i : 2*i+2]
	}
	return []string{value, strings.ToUpper(strings.Join(pairs, ":")), bare}, nil
}

// Unpad is a dotted quad of decimal octets, each of one to three digits, with the zeros that pad them removed.
func Unpad(t string) (string, bool) {
	parts := strings.Split(t, ".")
	if len(parts) != 4 {
		return "", false
	}
	for i, p := range parts {
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return "", false
		}
		n, _ := strconv.Atoi(p)
		if n > 255 {
			return "", false
		}
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, "."), true
}
