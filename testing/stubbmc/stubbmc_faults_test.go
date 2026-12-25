// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/roost/testing/stubbmc"
)

func TestFaults(t *testing.T) {
	t.Parallel()
	t.Run("T-STUB-004", func(t *testing.T) {
		t.Run("refusal windows", func(t *testing.T) {
			s, d := start(t, refuseScript())
			addr := s.Addr() // the windows must reopen this port, not another
			if got := d.Waiters(); got != 3 {
				t.Fatalf("%d timers pending after Start, want 3: the 0s window's end and both edges of the other", got)
			}
			var held *tls.Conn
			for _, c := range []struct {
				at      time.Duration
				refused bool
			}{
				{0, true}, {5*time.Second - time.Nanosecond, true}, {5 * time.Second, false},
				{10*time.Second - time.Nanosecond, false}, {10 * time.Second, true},
				{40*time.Second - time.Nanosecond, true}, {40 * time.Second, false},
			} {
				d.Advance(c.at - d.Now().Sub(epoch))
				err := dialErr(addr, failsafe)
				if refused := errors.Is(err, syscall.ECONNREFUSED); refused != c.refused || (!refused && err != nil) {
					t.Fatalf("at %v: dial error %v, want refused = %v", c.at, err, c.refused)
				}
				switch c.at {
				case 10*time.Second - time.Nanosecond:
					held = dial(t, addr)
				case 10 * time.Second:
					send(t, held, get("/redfish/v1"))
					if _, err := http.ReadResponse(bufio.NewReader(held), nil); err != nil {
						t.Fatalf("a connection opened before the window was not served inside it: %v", err)
					}
				}
			}
		})

		t.Run("the port stays the stub's inside a window and out, and Close frees it", func(t *testing.T) {
			s, d := start(t, refuseScript())
			addr := s.Addr()
			taken := func(when string) {
				t.Helper()
				if ln, err := net.Listen("tcp", addr); err == nil {
					ln.Close()
					t.Fatalf("%s: another listener took the stub's port", when)
				}
			}
			taken("inside a window")
			if !refused(addr) {
				t.Fatal("inside a window, a dial was not refused")
			}
			d.Advance(5 * time.Second)
			taken("between windows")
			d.Advance(5 * time.Second)
			taken("inside a later window")
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				t.Fatalf("after Close inside a window, the port is still held: %v", err)
			}
			ln.Close()
		})

		t.Run("connection faults, by accept order", func(t *testing.T) {
			s, _ := start(t, faultsConnectionsScript())
			if err := dialErr(s.Addr(), failsafe); !errors.Is(err, syscall.ECONNRESET) {
				t.Errorf("reset after accept: %v, want a reset", err)
			}
			var rh tls.RecordHeaderError
			if err := dialErr(s.Addr(), failsafe); !errors.As(err, &rh) {
				t.Errorf("TLS failure: %v, want a handshake that is not TLS", err)
			}
			if err := dialErr(s.Addr(), quietFor); !isTimeout(err) {
				t.Errorf("silent accept: %v, want a timeout", err)
			}
			if err := dialErr(s.Addr(), failsafe); err != nil {
				t.Errorf("fourth connection: %v, want it served", err)
			}
		})

		t.Run("rule faults", func(t *testing.T) {
			s, d := start(t, faultsRulesScript())
			c := dial(t, s.Addr())
			send(t, c, get("/redfish/v1/Reset"))
			if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.Is(err, syscall.ECONNRESET) {
				t.Errorf("reset before the status line: %d bytes, %v", n, err)
			}
			for _, f := range []struct {
				path, body string
				err        error
			}{
				{"/redfish/v1/MidBody", "abcd", syscall.ECONNRESET},
				{"/redfish/v1/Truncated", "", io.ErrUnexpectedEOF},
			} {
				c := dial(t, s.Addr())
				send(t, c, get(f.path))
				resp, err := http.ReadResponse(bufio.NewReader(c), nil)
				if err != nil {
					t.Fatalf("%s: the head should arrive whole: %v", f.path, err)
				}
				body, err := io.ReadAll(resp.Body)
				if !errors.Is(err, f.err) || string(body) != f.body {
					t.Errorf("%s: body %q, %v; want %q then %v", f.path, body, err, f.body, f.err)
				}
			}

			c = dial(t, s.Addr())
			send(t, c, get("/redfish/v1/CutHead"))
			if got, err := io.ReadAll(c); err != nil || string(got) != "HTTP/1.1 200 OK\r\nContent-Length: 8\r\n" {
				t.Errorf("a head cut before its blank line: %q, %v", got, err)
			}

			const stalledHead = "HTTP/1.1 200 OK\r\nContent-Length: 8\r\n"
			c = dial(t, s.Addr())
			send(t, c, get("/redfish/v1/StalledHead"))
			if got := readN(t, c, len(stalledHead)); got != stalledHead {
				t.Errorf("a head stalled before its blank line: %q", got)
			}
			quiet(t, c, "a head stalled before its blank line")
			c.Close()
			if err := s.WaitEvents(func(events []stubbmc.ConnEvent) bool {
				last := events[len(events)-1]
				return last.Kind == stubbmc.EventClose && last.By == stubbmc.SideClient
			}, failsafe); err != nil {
				t.Errorf("a stalled head the client hung up on: %v; want the close the client's", err)
			}

			c = dial(t, s.Addr())
			send(t, c, get("/redfish/v1/LateMidBody"))
			edge(t, d, c, 2*time.Second, "HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabcd") // the delay comes before the cut
			if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.Is(err, syscall.ECONNRESET) {
				t.Errorf("after the delayed half: %d bytes, %v; want a reset", n, err)
			}
		})
	})
}
