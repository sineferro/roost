// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/testing/stubbmc"
)

type caps struct{ requests, requestBytes, events, conns, createBody int }

var roomy = caps{requests: 1 << 10, requestBytes: 1 << 20, events: 1 << 10, conns: 1 << 10, createBody: 1 << 10}

// startCapped serves sc with the bounds c.
func startCapped(t *testing.T, sc *stubbmc.Script, c caps) *stubbmc.Server {
	t.Helper()
	s := stubbmc.New(sc, clock.NewDriven(epoch))
	stubbmc.LowerBounds(s, c.requests, c.requestBytes, c.events, c.conns, c.createBody)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// entryBytes is what one logged request counts against the log's byte bound.
func entryBytes(e stubbmc.Entry) int {
	n := len(e.Method) + len(e.Target)
	for _, h := range e.Headers {
		n += len(h.Name) + len(h.Value)
	}
	return n
}

func TestBounds(t *testing.T) {
	chassis := get("/redfish/v1/Chassis/1")
	// sendN sends n requests and wants each answered 200.
	sendN := func(t *testing.T, s *stubbmc.Server, n int) {
		t.Helper()
		for i := range n {
			if code, _ := exchange(t, s.Addr(), chassis); code != 200 {
				t.Fatalf("request %d: %d, want 200", i+1, code)
			}
		}
	}
	t.Run("the log holds its bound of requests; the next is answered 503, unlogged, and Close reports it", func(t *testing.T) {
		at := roomy
		at.requests = 3
		s := startCapped(t, headersScript(), at)
		sendN(t, s, 3)
		if err := s.Close(); err != nil {
			t.Fatalf("Close at the bound: %v", err)
		}
		s = startCapped(t, headersScript(), at)
		sendN(t, s, 3)
		if code, _ := exchange(t, s.Addr(), chassis); code != 503 {
			t.Errorf("the request past the bound: %d, want 503", code)
		}
		if n := len(s.Log()); n != 3 {
			t.Errorf("%d requests logged, want 3", n)
		}
		if err := s.Close(); err == nil {
			t.Error("Close passed over a request past the bound")
		}
	})
	t.Run("the log holds its bound of bytes; the request that would pass it is answered 503", func(t *testing.T) {
		s := startCapped(t, headersScript(), roomy)
		sendN(t, s, 1)
		size := entryBytes(s.Log()[0])
		for _, c := range []struct {
			bytes, logged int
		}{{2 * size, 2}, {2*size - 1, 1}} {
			capped := roomy
			capped.requestBytes = c.bytes
			s := startCapped(t, headersScript(), capped)
			sendN(t, s, c.logged)
			if code, _ := exchange(t, s.Addr(), chassis); code != 503 {
				t.Errorf("a bound of %d bytes, request %d: %d, want 503", c.bytes, c.logged+1, code)
			}
			if n := len(s.Log()); n != c.logged {
				t.Errorf("a bound of %d bytes: %d requests logged, want %d", c.bytes, n, c.logged)
			}
			if err := s.Close(); err == nil {
				t.Errorf("a bound of %d bytes: Close passed over a request past it", c.bytes)
			}
		}
	})
	t.Run("the connection events hold their bound; a connection past it is closed unserved", func(t *testing.T) {
		// Each connection logs three events: open, handshake and close.
		at := roomy
		at.events = 6
		s := startCapped(t, headersScript(), at)
		sendN(t, s, 2)
		if err := s.WaitEvents(func(ev []stubbmc.ConnEvent) bool { return len(ev) == 6 }, failsafe); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close at the bound: %v", err)
		}
		s = startCapped(t, headersScript(), at)
		sendN(t, s, 2)
		if err := s.WaitEvents(func(ev []stubbmc.ConnEvent) bool { return len(ev) == 6 }, failsafe); err != nil {
			t.Fatal(err)
		}
		if dialErr(s.Addr(), failsafe) == nil {
			t.Error("a connection past the events bound was served")
		}
		if n := len(s.Events()); n != 6 {
			t.Errorf("%d events, want 6", n)
		}
		if err := s.Close(); err == nil {
			t.Error("Close passed over a connection past the events bound")
		}
	})
	t.Run("open connections hold their bound; one past it is closed unserved, one after a close served", func(t *testing.T) {
		one := roomy
		one.conns = 1
		closedN := func(n int) func([]stubbmc.ConnEvent) bool {
			return func(ev []stubbmc.ConnEvent) bool {
				open := func(e stubbmc.ConnEvent) bool { return e.Kind != stubbmc.EventClose }
				return len(slices.DeleteFunc(slices.Clone(ev), open)) == n
			}
		}
		s := startCapped(t, headersScript(), one)
		// One after the other, each closed as the stub counts it before the next: never two open.
		for i := range 2 {
			sendN(t, s, 1)
			if err := s.WaitEvents(closedN(i+1), failsafe); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close with one connection open at a time: %v", err)
		}
		s = startCapped(t, headersScript(), one)
		held := dial(t, s.Addr())
		if err := held.Handshake(); err != nil {
			t.Fatal(err)
		}
		if dialErr(s.Addr(), failsafe) == nil {
			t.Error("a second open connection was served")
		}
		held.Close()
		closed := func(ev []stubbmc.ConnEvent) bool {
			return len(ev) > 0 && ev[len(ev)-1].Kind == stubbmc.EventClose
		}
		if err := s.WaitEvents(closed, failsafe); err != nil {
			t.Fatal(err)
		}
		if dialErr(s.Addr(), failsafe) != nil {
			t.Error("a connection after the first closed was not served")
		}
		if err := s.Close(); err == nil {
			t.Error("Close passed over a connection past the bound")
		}
	})
	t.Run("a session-create body over its bound is refused as unauthorised, and is no overflow", func(t *testing.T) {
		body := `{"UserName":"admin","Password":"fake-pass"}`
		capped := roomy
		capped.createBody = len(body) + 2
		for pad, want := range map[int]int{2: 201, 3: 401} {
			s := startCapped(t, sessionsScript(), capped)
			if code, _ := exchange(t, s.Addr(), createBody(body+strings.Repeat(" ", pad))); code != want {
				t.Errorf("a body %d bytes past the credentials, under a bound 2 past: %d, want %d", pad, code, want)
			}
			if err := s.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		}
	})
}

func TestCloseEndsWaits(t *testing.T) {
	sc := timingScript()
	d := clock.NewDriven(epoch)
	s := stubbmc.New(sc, d)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	c := dial(t, s.Addr())
	send(t, c, get("/redfish/v1/Delayed"))
	armed(t, d, 1)
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case <-done:
	case <-time.After(failsafe):
		t.Fatal("Close did not end a pending delay")
	}
	if _, err := c.Read(make([]byte, 1)); err == nil || isTimeout(err) {
		t.Fatalf("the delayed connection was not closed (read: %v)", err)
	}
	if n := d.Waiters(); n != 0 {
		t.Fatalf("%d timers still pending after Close", n)
	}
}

func refused(addr string) bool { return errors.Is(dialErr(addr, failsafe), syscall.ECONNREFUSED) }

func TestRefusalWindowEdges(t *testing.T) {
	t.Run("overlapping windows refuse until the last ends", func(t *testing.T) {
		d := clock.NewDriven(epoch)
		s := startScript(t,
			&stubbmc.Script{Refuse: []stubbmc.Window{{From: 10 * time.Second, For: 20 * time.Second},
				{From: 20 * time.Second, For: 20 * time.Second}}}, d)
		for _, c := range []struct {
			at      time.Duration
			refused bool
		}{{9 * time.Second, false}, {10 * time.Second, true}, {30 * time.Second, true}, {40*time.Second - time.Nanosecond, true},
			{40 * time.Second, false}} {
			d.Advance(c.at - d.Now().Sub(epoch))
			if got := refused(s.Addr()); got != c.refused {
				t.Fatalf("at %v: refused = %v, want %v", c.at, got, c.refused)
			}
		}
	})
	t.Run("on the real clock, a window from 0s refuses from Start", func(t *testing.T) {
		s := startScript(t, &stubbmc.Script{Refuse: []stubbmc.Window{{From: 0, For: time.Hour}}}, clock.Real())
		if !refused(s.Addr()) {
			t.Fatal("a dial right after Start was accepted")
		}
	})
	t.Run("on the real clock, a zero-length window leaves the stub listening", func(t *testing.T) {
		// Its two edges fire together on other goroutines, in either order; repeat to meet both.
		for i := range 20 {
			clk := &countedFires{Clock: clock.Real(), ran: make(chan struct{}, 2)}
			s := startScript(t, &stubbmc.Script{Refuse: []stubbmc.Window{{From: time.Millisecond, For: 0}}}, clk)
			for range 2 {
				select {
				case <-clk.ran:
				case <-time.After(failsafe):
					t.Fatalf("run %d: the window's edges did not both fire", i)
				}
			}
			if refused(s.Addr()) {
				t.Fatalf("run %d: still refused after both edges fired", i)
			}
		}
	})
	// On TCP the stub holds its port through a window; an in-memory network has no such hold.
	t.Run("Close reports a port lost during a window", func(t *testing.T) {
		d := clock.NewDriven(epoch)
		var p stubbmc.Pipes
		s := stubbmc.New(&stubbmc.Script{Refuse: []stubbmc.Window{{From: time.Second, For: time.Second}}}, d)
		if err := s.StartOn(&p); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		thief, err := p.Listen(s.Addr())
		if err != nil {
			t.Fatalf("taking the port inside the window: %v", err)
		}
		defer thief.Close()
		d.Advance(time.Second)
		if err := s.Close(); err == nil {
			t.Fatal("Close = nil after the stub could not take its port back")
		}
	})
	t.Run("Close leaves no window timer", func(t *testing.T) {
		d := clock.NewDriven(epoch)
		s := stubbmc.New(&stubbmc.Script{Refuse: []stubbmc.Window{{From: time.Second, For: time.Second}}}, d)
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if n := d.Waiters(); n != 0 {
			t.Fatalf("%d timers pending after Close", n)
		}
	})
}

func TestStubErrors(t *testing.T) {
	s, _ := start(t, mockupScript())
	for name, c := range map[string]struct{ req, want string }{
		"401": {request("GET", "/redfish/v1/Systems", ""),
			"HTTP/1.1 401 Unauthorized\r\nWWW-Authenticate: Basic realm=\"stubbmc\"\r\nContent-Length: 0\r\n\r\n"},
		"404": {get("/redfish/v1/NoSuchThing"), "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"},
		"405 PATCH": {request("PATCH", "/redfish/v1/Systems", auth),
			"HTTP/1.1 405 Method Not Allowed\r\nAllow: GET, HEAD\r\nContent-Length: 0\r\n\r\n"},
		"405 OPTIONS": {request("OPTIONS", "/redfish/v1/Systems", auth),
			"HTTP/1.1 405 Method Not Allowed\r\nAllow: GET, HEAD\r\nContent-Length: 0\r\n\r\n"},
	} {
		if got := rawExchange(t, s.Addr(), c.req); string(got) != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}

func TestServerLifecycle(t *testing.T) {
	t.Run("Log returns a copy", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		exchange(t, s.Addr(), get("/redfish/v1"))
		first := s.Log()
		first[0].Headers[0].Value = "changed"
		if s.Log()[0].Headers[0].Value == "changed" {
			t.Fatal("changing a returned entry changed the stub's log")
		}
	})
	t.Run("Events returns a copy", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		dial(t, s.Addr())
		first := waitEvents(t, s, "the open", sawEvent(1, stubbmc.EventOpen))
		first[0].ConnID = 99
		if s.Events()[0].ConnID == 99 {
			t.Fatal("changing a returned event changed the stub's events")
		}
	})
	t.Run("Start twice, or after Close, is refused", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		if s.Start() == nil {
			t.Fatal("second Start = nil")
		}
		sc := mockupScript()
		never := stubbmc.New(sc, clock.NewDriven(epoch))
		never.Close()
		if never.Start() == nil {
			t.Fatal("Start after Close = nil")
		}
	})
	t.Run("a body cut short is logged as the bytes that arrived", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		c := dial(t, s.Addr())
		send(t, c, "POST /redfish/v1 HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\nContent-Length: 100\r\n\r\nabcdef")
		c.Close()
		sum := sha256.Sum256([]byte("abcdef"))
		want := hex.EncodeToString(sum[:])
		cut := func(l []stubbmc.Entry) bool { return len(l) == 1 && l[0].BodyLen == 6 && l[0].BodySHA256 == want }
		if err := s.WaitLog(cut, failsafe); err != nil {
			t.Fatalf("log = %+v, want one entry with the 6 bytes received and their hash: %v", s.Log(), err)
		}
	})
	t.Run("a script without a tree answers 404 to tree paths", func(t *testing.T) {
		sc := noTreeScript()
		t.Chdir(tree) // a missing tree must not fall back to the working directory
		s := stubbmc.New(sc, clock.NewDriven(epoch))
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if code, _ := exchange(t, s.Addr(), get("/redfish/v1")); code != 404 {
			t.Fatalf("GET /redfish/v1 = %d, want 404", code)
		}
	})
}

func TestClose(t *testing.T) {
	sc := mockupScript()
	s := stubbmc.New(sc, clock.NewDriven(epoch))
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	c := dial(t, s.Addr())
	// An unfinished head keeps the connection's goroutine inside ReadRequest, so only Close can end it.
	io.WriteString(c, "GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n")
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(failsafe):
		t.Fatal("Close did not return with a connection open")
	}
	c.SetReadDeadline(time.Now().Add(failsafe))
	if _, err := c.Read(make([]byte, 1)); err == nil || isTimeout(err) {
		t.Fatalf("the open connection was not closed (read: %v)", err)
	}
	if nc, err := net.DialTimeout("tcp", s.Addr(), time.Second); err == nil {
		nc.Close()
		t.Fatal("the stub still accepts connections after Close")
	}
}

func TestWaitLog(t *testing.T) {
	s, _ := start(t, mockupScript())
	exchange(t, s.Addr(), get("/redfish/v1"))
	if err := s.WaitLog(func(l []stubbmc.Entry) bool { return len(l) == 2 }, 100*time.Millisecond); err == nil {
		t.Fatal("WaitLog on a condition that never holds returned nil, want a timeout")
	}
}

func TestCloseEndsConnectionsOnTheStubSide(t *testing.T) {
	s, _ := start(t, mockupScript())
	dial(t, s.Addr())
	waitEvents(t, s, "the handshake", sawEvent(1, stubbmc.EventHandshake))
	s.Close()
	if got := eventsOf(s.Events(), 1); len(got) != 3 || got[2].Kind != stubbmc.EventClose || got[2].By != stubbmc.SideStub {
		t.Fatalf("after Close: %+v, want open, handshake and a close by the stub", got)
	}
}

func TestWaitEventsTimesOut(t *testing.T) {
	s, _ := start(t, mockupScript())
	if err := s.WaitEvents(sawEvent(1, stubbmc.EventOpen), 100*time.Millisecond); err == nil {
		t.Fatal("WaitEvents with no connection returned nil, want a timeout")
	}
}
