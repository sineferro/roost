// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"time"

	"github.com/sineferro/roost/format/capdir"
)

var (
	errPin       = errors.New("capture: the leaf certificate is not the pinned one")
	errUntrusted = errors.New("capture: the leaf certificate is not trusted")
)

// port is u's port, or https's own when it names none.
func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return "443"
}

// resolve looks the target's name up once, with the run's resolver. A signal during the lookup
// ends the run as a signal does anywhere else.
func (s *state) resolve(ctx context.Context) *stop {
	host := s.r.Target.Hostname()
	if a, err := netip.ParseAddr(host); err == nil {
		s.addrs = []netip.Addr{a}
		return nil
	}
	t := s.r.Clock.Now()
	addrs, err := s.r.Resolver.LookupNetIP(ctx, "ip", host)
	s.dns = s.r.Clock.Now().Sub(t)
	switch {
	case ctx.Err() != nil:
		return stopped(capdir.StopSignal)
	case err != nil:
		return stopped(capdir.StopUnreachable)
	}
	s.addrs = addrs
	return nil
}

// dial tries the target's addresses in order and keeps the first that connects for every later
// connection. The address the wire client was given is the name, which is not dialled again. Of several,
// each has its share of the exchange's time, so one that never connects leaves the next its turn.
func (s *state) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	share := s.r.Limits.Timeout / time.Duration(max(len(s.addrs), 1))
	var errs []error
	for _, a := range s.addrs {
		conn, err := s.dialWithin(ctx, share, len(s.addrs) > 1, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			s.addrs = []netip.Addr{a}
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// dialWithin dials addr, given up after d when bounded.
func (s *state) dialWithin(ctx context.Context, d time.Duration, bounded bool, network, addr string) (net.Conn, error) {
	if !bounded {
		return s.r.Dial(ctx, network, addr)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t := s.r.Clock.AfterFunc(d, cancel)
	defer t.Stop()
	return s.r.Dial(ctx, network, addr)
}

// verify records the first handshake's facts, warning then when the leaf is taken unverified, and holds every
// leaf to the pin.
func (s *state) verify(cs tls.ConnectionState) error {
	leaf := cs.PeerCertificates[0]
	sum := sha256.Sum256(leaf.Raw)
	fingerprint := hex.EncodeToString(sum[:])
	if !s.tlsSeen {
		s.tlsSeen = true
		s.c.TLS = capdir.TLSFacts{Version: tls.VersionName(cs.Version), Cipher: tls.CipherSuiteName(cs.CipherSuite),
			LeafSHA256: fingerprint, Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String()}
		if s.pin == nil && s.r.Insecure {
			if s.r.Log != nil {
				s.r.Log.Warn("the leaf certificate is not pinned: pass its leafSha256 as --tls-fingerprint to pin it",
					"leafSha256", fingerprint)
			}
			// Unverified, the first leaf is all the run knows of the BMC: a later connection must present it too.
			s.pin = sum[:]
		}
	}
	if s.pin != nil && !bytes.Equal(sum[:], s.pin) {
		if s.pinFailed == "" {
			s.pinFailed = fingerprint
		}
		return errPin
	}
	s.trusted = true
	return nil
}

// untrusted notes the first leaf a verification refused, as verify notes one the pin refused. It logs the leaf's
// SHA-256 and never the verifier's words, which quote the certificate's names.
func (s *state) untrusted(e *tls.CertificateVerificationError) error {
	if s.pinFailed == "" && len(e.UnverifiedCertificates) > 0 {
		sum := sha256.Sum256(e.UnverifiedCertificates[0].Raw)
		s.pinFailed = hex.EncodeToString(sum[:])
		if s.r.Log != nil {
			s.r.Log.Error("the leaf certificate is not trusted: check its leafSha256 against the BMC and pass it as "+
				"--tls-fingerprint, or give the CAs that sign it as ca", "leafSha256", s.pinFailed)
		}
	}
	return errUntrusted
}
