// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/libhootl/files/bounded"
	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/capdir"
)

func TestDescribe(t *testing.T) {
	const quoted = "QUOTED-BY-THE-LIBRARY"
	library := errors.New("x509: cannot parse URI " + quoted)
	_, malformed := wire.ReadRequest(bufio.NewReader(strings.NewReader("NOT A REQUEST LINE " + quoted + "\r\n\r\n")))
	invalid := wire.WriteRequestHead(io.Discard, &wire.Request{Method: "GET", Target: "/a b" + quoted})
	for _, c := range []struct {
		err  error
		want string
	}{
		{errRefused, "refused by policy"},
		{errRedacted, "its target holds a redaction"},
		{fmt.Errorf("%w: %w", wire.ErrHandshake, errPin), "pin"},
		{wire.ErrTimeout, "timeout"},
		{bounded.ErrTooLong, "body over 1024 bytes"},
		{malformed, malformed.Error()},
		{invalid, invalid.Error()},
		{fmt.Errorf("%w: %w", wire.ErrHandshake, library), "tls handshake failed"},
		{fmt.Errorf("%w: %w", wire.ErrHandshake, tls.AlertError(40)), "tls handshake failed"},
		{&net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, "reset"},
		{&net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}, "reset"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, "refused"},
		{io.ErrUnexpectedEOF, "EOF"},
		{io.EOF, "EOF"},
		{context.Canceled, "cancelled"},
		{errors.Join(errors.New("dial 10.0.0.1: "+quoted), errors.New("dial 10.0.0.2: "+quoted)), "connection failed"},
		{library, "connection failed"},
	} {
		if got := describe(c.err, 1024); got != c.want || strings.Contains(got, quoted) {
			t.Errorf("describe(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// TestWordsReadBack pins that a resume reads back, from a line's words, each error the run's decisions tell apart,
// and no other.
func TestWordsReadBack(t *testing.T) {
	for _, err := range []error{errRefused, errEventStream, errPin, wire.ErrTimeout, capdir.ErrCoding, errRedacted,
		bounded.ErrTooLong} {
		if back := errorOf(describe(err, 1024), 1024); back != err {
			t.Errorf("%v read back as %v", err, back)
		}
	}
	for _, kind := range []error{wire.ErrMalformed, wire.ErrInvalid} {
		words := describe(fmt.Errorf("%w: a rule", kind), 1024)
		if back := errorOf(words, 1024); !errors.Is(back, kind) || back.Error() != words {
			t.Errorf("%q read back as %v, want %v", words, back, kind)
		}
	}
	if back := errorOf("connection failed", 1024); errors.Is(back, errRedacted) || errors.Is(back, errRefused) {
		t.Errorf("other words read back as %v", back)
	}
}
