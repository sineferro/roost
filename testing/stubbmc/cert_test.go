// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/testing/stubbmc"
)

// writeCert writes name.crt and name.key into dir and returns the certificate's DER.
func writeCert(t *testing.T, dir, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: epoch.Add(-time.Hour), NotAfter: epoch.Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for file, block := range map[string]*pem.Block{
		name + ".crt": {Type: "CERTIFICATE", Bytes: der},
		name + ".key": {Type: "PRIVATE KEY", Bytes: keyDER},
	} {
		if err := os.WriteFile(filepath.Join(dir, file), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return der
}

func sha256Hex(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func cn(der []byte) string {
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return "an unparseable certificate"
	}
	return "CN=" + c.Subject.CommonName
}

func dialSNI(t *testing.T, addr, sni string) *tls.Conn {
	t.Helper()
	cfg := insecure.Clone()
	cfg.ServerName = sni
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: failsafe}, "tcp", addr, cfg)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.SetDeadline(time.Now().Add(failsafe)); err != nil {
		t.Fatal(err)
	}
	return c
}

func presented(c *tls.Conn) []byte { return c.ConnectionState().PeerCertificates[0].Raw }

func TestCertificateSwap(t *testing.T) {
	t.Run("T-STUB-200", func(t *testing.T) {
		t.Run("at a request ordinal, from files", func(t *testing.T) {
			dir := t.TempDir()
			a, b := writeCert(t, dir, "a"), writeCert(t, dir, "b")
			pairs := make([]*tls.Certificate, 2)
			for i, name := range []string{"a", "b"} {
				pair, err := tls.LoadX509KeyPair(filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key"))
				if err != nil {
					t.Fatal(err)
				}
				pairs[i] = &pair
			}
			sc := &stubbmc.Script{TLS: &stubbmc.TLS{Cert: pairs[0], Swap: &stubbmc.Swap{Ordinal: 4, Cert: pairs[1]}}}
			s := startScript(t, sc, clock.NewDriven(epoch))

			// Requests 1 to 3 share the first connection and the second opens after request 2, so the
			// swap at request 4 counts requests, not connections, with a handshake on either side of it.
			first := dial(t, s.Addr())
			br := bufio.NewReader(first)
			keepAlive := func() {
				t.Helper()
				send(t, first, "GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n\r\n")
				resp, err := http.ReadResponse(br, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
			}
			keepAlive()
			keepAlive()
			seen := map[int][]byte{1: presented(first), 2: presented(dial(t, s.Addr()))}
			keepAlive()
			for conn := 3; conn <= 4; conn++ {
				c := dial(t, s.Addr())
				seen[conn] = presented(c)
				send(t, c, request("GET", "/redfish/v1", ""))
				if _, err := io.ReadAll(c); err != nil {
					t.Fatalf("connection %d: %v", conn, err)
				}
			}
			// A TLS 1.3 client finishes its handshake before the stub reads its Finished, so the stub's
			// record of a handshake can trail the client's view of it.
			events := waitEvents(t, s, "four handshakes", func(e []stubbmc.ConnEvent) bool {
				return sawEvent(1, stubbmc.EventHandshake)(e) && sawEvent(2, stubbmc.EventHandshake)(e) &&
					sawEvent(3, stubbmc.EventHandshake)(e) && sawEvent(4, stubbmc.EventHandshake)(e)
			})
			for conn, want := range map[int][]byte{1: a, 2: a, 3: b, 4: b} {
				if !slices.Equal(seen[conn], want) {
					t.Errorf("connection %d's handshake presented %s, want %s", conn, cn(seen[conn]), cn(want))
				}
				if got := handshakeOf(t, events, conn).Fingerprint; got != sha256Hex(seen[conn]) {
					t.Errorf("connection %d's handshake event has fingerprint %s, want %s", conn, got, sha256Hex(seen[conn]))
				}
			}
		})

		t.Run("at a driven time, to a file", func(t *testing.T) {
			dir := t.TempDir()
			b := writeCert(t, dir, "b")
			pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "b.crt"), filepath.Join(dir, "b.key"))
			if err != nil {
				t.Fatal(err)
			}
			d := clock.NewDriven(epoch)
			s := startScript(t, &stubbmc.Script{TLS: &stubbmc.TLS{Swap: &stubbmc.Swap{At: 10 * time.Second, Cert: &pair}}}, d)
			d.Advance(10*time.Second - time.Nanosecond)
			if got := presented(dialSNI(t, s.Addr(), "")); slices.Equal(got, b) {
				t.Fatal("a nanosecond before the swap time, the swap's certificate")
			}
			d.Advance(time.Nanosecond)
			if got := presented(dialSNI(t, s.Addr(), "")); !slices.Equal(got, b) {
				t.Fatalf("at the swap time: %s, want %s", cn(got), cn(b))
			}
		})

		t.Run("at a driven time, generated", func(t *testing.T) {
			// Far from the wall clock, so a certificate dated from it would show.
			start := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
			d := clock.NewDriven(start.Add(-time.Minute))
			s := stubbmc.New(&stubbmc.Script{TLS: &stubbmc.TLS{Swap: &stubbmc.Swap{At: 10 * time.Second}}}, d)
			d.Advance(time.Minute) // at runs from Start, not New
			if err := s.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			initial := presented(dialSNI(t, s.Addr(), ""))
			d.Advance(10*time.Second - time.Nanosecond)
			if before := presented(dialSNI(t, s.Addr(), "")); !slices.Equal(before, initial) {
				t.Fatalf("a nanosecond before the swap: %s, want the certificate presented at the start", cn(before))
			}

			raw, err := net.DialTimeout("tcp", s.Addr(), failsafe)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			waitEvents(t, s, "the third open", sawEvent(3, stubbmc.EventOpen))
			d.Advance(time.Nanosecond)
			late := tls.Client(raw, insecure)
			if err := late.SetDeadline(time.Now().Add(failsafe)); err != nil {
				t.Fatal(err)
			}
			if err := late.Handshake(); err != nil {
				t.Fatal(err)
			}
			swapped := presented(late)
			if slices.Equal(swapped, initial) {
				t.Fatal("a connection accepted before the swap time but handshaking at it saw the first certificate")
			}
			if after := presented(dialSNI(t, s.Addr(), "")); !slices.Equal(after, swapped) {
				t.Fatalf("after the swap: %s, then %s", cn(swapped), cn(after))
			}
			for name, der := range map[string][]byte{"first": initial, "second": swapped} {
				c, err := x509.ParseCertificate(der)
				if err != nil {
					t.Fatal(err)
				}
				if c.NotBefore.After(start) || !c.NotAfter.After(start) || c.NotAfter.After(start.AddDate(1, 0, 0)) {
					t.Errorf("%s certificate valid %v to %v, want a span around the driven start %v", name, c.NotBefore,
						c.NotAfter, start)
				}
			}
			got := eventsOf(waitEvents(t, s, "the third handshake", sawEvent(3, stubbmc.EventHandshake)), 3)
			if len(got) < 2 || !got[0].At.Equal(start.Add(10*time.Second-time.Nanosecond)) ||
				!got[1].At.Equal(start.Add(10*time.Second)) {
				t.Fatalf("connection 3: %+v, want its open a nanosecond before the swap and its handshake at it", got)
			}
		})
	})
}

func TestTLSFacts(t *testing.T) {
	t.Run("T-STUB-201", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		named := presented(dialSNI(t, s.Addr(), "bmc.example"))
		unnamed := presented(dialSNI(t, s.Addr(), "")) // an IP literal, so no SNI
		events := waitEvents(t, s, "both handshakes", func(e []stubbmc.ConnEvent) bool {
			return sawEvent(1, stubbmc.EventHandshake)(e) && sawEvent(2, stubbmc.EventHandshake)(e)
		})
		if e := handshakeOf(t, events, 1); e.SNI != "bmc.example" || e.Fingerprint != sha256Hex(named) {
			t.Errorf("with SNI: %q, %s; want bmc.example and %s", e.SNI, e.Fingerprint, sha256Hex(named))
		}
		if e := handshakeOf(t, events, 2); e.SNI != "" || e.Fingerprint != sha256Hex(unnamed) {
			t.Errorf("without SNI: %q, %s; want none and %s", e.SNI, e.Fingerprint, sha256Hex(unnamed))
		}
	})
}
