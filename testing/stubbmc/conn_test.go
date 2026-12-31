// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/testing/stubbmc"
)

func handshakeOf(t *testing.T, events []stubbmc.ConnEvent, conn int) stubbmc.ConnEvent {
	t.Helper()
	i := slices.IndexFunc(events, func(e stubbmc.ConnEvent) bool { return e.ConnID == conn && e.Kind == stubbmc.EventHandshake })
	if i < 0 {
		t.Fatalf("connection %d has no handshake event in %+v", conn, events)
	}
	return events[i]
}

func TestConnectionEvents(t *testing.T) {
	t.Parallel()
	t.Run("T-STUB-202", func(t *testing.T) {
		t.Run("each kind of connection", func(t *testing.T) {
			sc := timingScript()
			sc.Connections = []stubbmc.ConnRule{{Ordinal: 6, Fault: stubbmc.ConnReset}, {Ordinal: 7, Fault: stubbmc.ConnTLSFail},
				{Ordinal: 8, Fault: stubbmc.ConnSilent}}
			d := clock.NewDriven(epoch)
			s := startScript(t, sc, d)

			c := dial(t, s.Addr())
			send(t, c, "GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n\r\n")
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			d.Advance(7 * time.Second)
			c.Close()
			want := []stubbmc.ConnEvent{
				{ConnID: 1, Kind: stubbmc.EventOpen, At: epoch},
				{ConnID: 1, Kind: stubbmc.EventHandshake, At: epoch, Fingerprint: sha256Hex(presented(c))},
				{ConnID: 1, Kind: stubbmc.EventClose, At: epoch.Add(7 * time.Second), By: stubbmc.SideClient},
			}
			if got := closed(t, s, 1); !slices.Equal(got, want) {
				t.Fatalf("connection 1: %+v, want %+v", got, want)
			}
			if l := s.Log(); len(l) != 1 || l[0].ConnID != 1 || !l[0].Arrived.Equal(epoch) {
				t.Fatalf("log %+v, want the one request on connection 1 between its open and close", l)
			}

			rawExchange(t, s.Addr(), get("/redfish/v1")) // Connection: close, so the stub ends it
			if got := closed(t, s, 2); len(got) != 3 || got[2].By != stubbmc.SideStub {
				t.Fatalf("connection 2: %+v, want open, handshake and a close by the stub", got)
			}

			c = dial(t, s.Addr())
			send(t, c, get("/redfish/v1/Delayed"))
			armed(t, d, 1)
			c.Close()
			if got := closed(t, s, 3); len(got) != 3 || got[2].By != stubbmc.SideClient {
				t.Fatalf("connection 3, left mid-response: %+v, want a close by the client", got)
			}

			raw, err := net.DialTimeout("tcp", s.Addr(), failsafe)
			if err != nil {
				t.Fatal(err)
			}
			waitEvents(t, s, "the plain TCP open", sawEvent(4, stubbmc.EventOpen))
			raw.Close()
			noTLS := []stubbmc.ConnEvent{
				{ConnID: 4, Kind: stubbmc.EventOpen, At: d.Now()},
				{ConnID: 4, Kind: stubbmc.EventClose, At: d.Now(), By: stubbmc.SideClient},
			}
			if got := closed(t, s, 4); !slices.Equal(got, noTLS) {
				t.Fatalf("connection 4, without TLS: %+v, want %+v", got, noTLS)
			}

			// A client that verifies refuses the self-signed certificate, so it hangs up mid-handshake.
			if _, err := tls.DialWithDialer(&net.Dialer{Timeout: failsafe}, "tcp", s.Addr(), &tls.Config{}); err == nil {
				t.Fatal("a verifying client accepted the self-signed certificate")
			}
			aborted := []stubbmc.ConnEvent{
				{ConnID: 5, Kind: stubbmc.EventOpen, At: d.Now()},
				{ConnID: 5, Kind: stubbmc.EventClose, At: d.Now(), By: stubbmc.SideClient},
			}
			if got := closed(t, s, 5); !slices.Equal(got, aborted) {
				t.Fatalf("connection 5, aborted mid-handshake: %+v, want %+v", got, aborted)
			}

			// reset, tls-fail, silent
			for i, by := range []stubbmc.Side{stubbmc.SideStub, stubbmc.SideClient, stubbmc.SideClient} {
				conn := 6 + i
				// silent never answers, so its dial is held only briefly.
				if dialErr(s.Addr(), 200*time.Millisecond) == nil {
					t.Fatalf("connection %d, under a fault, completed a handshake", conn)
				}
				want := []stubbmc.ConnEvent{
					{ConnID: conn, Kind: stubbmc.EventOpen, At: d.Now()},
					{ConnID: conn, Kind: stubbmc.EventClose, At: d.Now(), By: by},
				}
				if got := closed(t, s, conn); !slices.Equal(got, want) {
					t.Errorf("connection %d: %+v, want %+v", conn, got, want)
				}
			}
		})

		t.Run("refused handshakes", func(t *testing.T) {
			s, _ := start(t, mockupScript())
			raw, err := net.DialTimeout("tcp", s.Addr(), failsafe)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if err := raw.SetDeadline(time.Now().Add(failsafe)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(raw, "GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadAll(raw); isTimeout(err) {
				t.Fatal("a plain-HTTP client waiting on the stub was never let go")
			}
			old := insecure.Clone()
			old.MinVersion, old.MaxVersion = tls.VersionTLS10, tls.VersionTLS10
			if _, err := tls.DialWithDialer(&net.Dialer{Timeout: failsafe}, "tcp", s.Addr(), old); err == nil {
				t.Fatal("a TLS 1.0 client completed a handshake")
			}
			for conn := 1; conn <= 2; conn++ {
				if got := closed(t, s, conn); len(got) != 2 || got[1].By != stubbmc.SideStub {
					t.Errorf("connection %d: %+v, want open and a close by the stub, no handshake", conn, got)
				}
			}
		})

		t.Run("the side that ends each", func(t *testing.T) {
			const (
				readsToEnd    = iota // the client waits for the stub to end it
				leaves               // the client hangs up once the request is logged
				leavesWaiting        // the client hangs up while a wait is armed
			)
			req := func(method, path, extra string) string {
				return method + " " + path + " HTTP/1.1\r\nHost: stub\r\n" + extra + "\r\n"
			}
			for _, c := range []struct {
				name   string
				req    string
				logged int
				how    int
				by     stubbmc.Side
			}{
				{"a malformed request", "NOT HTTP\r\n\r\n", 1, readsToEnd, stubbmc.SideStub},
				{"reset", req("GET", "/reset", ""), 1, readsToEnd, stubbmc.SideStub},
				{"reset-mid-body", req("GET", "/mid", ""), 1, readsToEnd, stubbmc.SideStub},
				{"close-after-headers", req("GET", "/cut", ""), 1, readsToEnd, stubbmc.SideStub},
				{"an unframed response", req("GET", "/unframed", ""), 1, readsToEnd, stubbmc.SideStub},
				{"HTTP/1.0", "GET /framed HTTP/1.0\r\n\r\n", 1, readsToEnd, stubbmc.SideStub},
				{"a hung request", req("GET", "/hang", ""), 1, leaves, stubbmc.SideClient},
				{"a keep-alive request", req("GET", "/framed", ""), 1, leaves, stubbmc.SideClient},
				{"a body cut short", req("POST", "/framed", "Content-Length: 100\r\n") + "abc", 1, leaves, stubbmc.SideClient},
				{"100-continue, then leaving", req("POST", "/framed", "Expect: 100-continue\r\nContent-Length: 100\r\n"), 1,
					leaves, stubbmc.SideClient},
				{"a delay", req("GET", "/delay", ""), 1, leavesWaiting, stubbmc.SideClient},
				{"a trickle", req("GET", "/trickle", ""), 1, leavesWaiting, stubbmc.SideClient},
				{"a repeat", req("GET", "/repeat", ""), 1, leavesWaiting, stubbmc.SideClient},
				{"a delay before reset-mid-body", req("GET", "/late-mid", ""), 1, leavesWaiting, stubbmc.SideClient},
				{"a delay with a request pipelined behind it", req("GET", "/delay", "") + req("GET", "/framed", ""), 2,
					leavesWaiting, stubbmc.SideClient},
			} {
				t.Run(c.name, func(t *testing.T) {
					s, d := start(t, sidesScript())
					conn := dial(t, s.Addr())
					send(t, conn, c.req)
					waitLog(t, s, c.logged)
					switch c.how {
					case readsToEnd:
						_, _ = io.ReadAll(conn)
					case leavesWaiting:
						armed(t, d, 1)
						conn.Close()
					case leaves:
						conn.Close()
					}
					got := closed(t, s, 1)
					if last := got[len(got)-1]; last.By != c.by {
						t.Errorf("closed by %s, want %s", last.By, c.by)
					}
					if n := d.Waiters(); n != 0 {
						t.Errorf("%d timers pending once the connection closed", n)
					}
				})
			}
		})
	})
}

func TestUploads(t *testing.T) {
	t.Run("T-STUB-216", func(t *testing.T) {
		s, d := start(t, mockupScript())
		c := dial(t, s.Addr())
		send(t, c, "POST /redfish/v1/Systems HTTP/1.1\r\nHost: stub\r\n"+auth+
			"\r\nContent-Length: 8\r\nConnection: close\r\n\r\n")
		waitLog(t, s, 1)
		d.Advance(5 * time.Second)
		send(t, c, "abcd")
		halfway := func(l []stubbmc.Entry) bool { return l[0].BodyLen == 4 }
		if err := s.WaitLog(halfway, failsafe); err != nil {
			t.Fatalf("the first half was not logged while the client held the rest: %v", err)
		}
		if e := s.Log()[0]; !e.FirstByte.Equal(epoch.Add(5*time.Second)) || e.BodySHA256 != "" {
			t.Fatalf("mid-upload: FirstByte %v, BodySHA256 %q; want +5s and no hash yet", e.FirstByte, e.BodySHA256)
		}
		d.Advance(2 * time.Second)
		send(t, c, "efgh")
		sum := sha256.Sum256([]byte("abcdefgh"))
		done := func(l []stubbmc.Entry) bool { return l[0].BodySHA256 == hex.EncodeToString(sum[:]) }
		if err := s.WaitLog(done, failsafe); err != nil {
			t.Fatalf("the whole body was not logged with its hash: %v", err)
		}
		if e := s.Log()[0]; e.BodyLen != 8 || !e.FirstByte.Equal(epoch.Add(5*time.Second)) || !e.Arrived.Equal(epoch) {
			t.Fatalf("finished upload: BodyLen %d, FirstByte %v, Arrived %v; want 8, +5s and the epoch", e.BodyLen, e.FirstByte,
				e.Arrived)
		}
	})
}

func TestRequestBodies(t *testing.T) {
	s, _ := start(t, mockupScript())
	t.Run("Expect: 100-continue gets 100 Continue before the body", func(t *testing.T) {
		c := dial(t, s.Addr())
		send(t, c, "POST /redfish/v1/Systems HTTP/1.1\r\nHost: stub\r\n"+auth+
			"\r\nExpect: 100-continue\r\nContent-Length: 2\r\nConnection: close\r\n\r\n")
		br := bufio.NewReader(c)
		if got := readN(t, br, len("HTTP/1.1 100 Continue\r\n\r\n")); got != "HTTP/1.1 100 Continue\r\n\r\n" {
			t.Fatalf("before the body: %q", got)
		}
		send(t, c, "{}")
		if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != 405 {
			t.Fatalf("after the body: %v, %v", resp, err)
		}
	})
	t.Run("a body cut short is answered with nothing", func(t *testing.T) {
		c := dial(t, s.Addr())
		send(t, c, "POST /redfish/v1/Systems HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\nContent-Length: 8\r\n\r\nabcd")
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(c); err != nil || len(b) != 0 {
			t.Fatalf("after the client stopped sending: %q, %v; want the connection closed unanswered", b, err)
		}
	})
}

func TestKeepAlive(t *testing.T) {
	s, _ := start(t, mockupScript())
	// stillOpen sends req, reads its answer, then reports whether a second request is answered.
	stillOpen := func(t *testing.T, req string) bool {
		t.Helper()
		c := dial(t, s.Addr())
		io.WriteString(c, req)
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatalf("first request: %v", err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("first request: status %d", resp.StatusCode)
		}
		io.Copy(io.Discard, resp.Body)
		io.WriteString(c, "GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\n\r\n")
		_, err = http.ReadResponse(br, nil)
		return err == nil
	}
	req := func(proto, connection string) string {
		h := ""
		if connection != "" {
			h = "Connection: " + connection + "\r\n"
		}
		return "GET /redfish/v1 " + proto + "\r\nHost: stub\r\n" + auth + "\r\n" + h + "\r\n"
	}
	for _, c := range []struct {
		name, proto, connection string
		open                    bool
	}{
		{"HTTP/1.1 keeps it", "HTTP/1.1", "", true},
		{"HTTP/1.0 keep-alive keeps it", "HTTP/1.0", "keep-alive", true},
		{"HTTP/1.0 closes it", "HTTP/1.0", "", false},
		{"close in upper case", "HTTP/1.1", "CLOSE", false},
		{"close in a token list", "HTTP/1.1", "foo, close", false},
	} {
		if got := stillOpen(t, req(c.proto, c.connection)); got != c.open {
			t.Errorf("%s: connection open = %v, want %v", c.name, got, c.open)
		}
	}
}

func TestMalformedRequest(t *testing.T) {
	s, _ := start(t, mockupScript())
	const refused = "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n"
	// rawExchange reads to EOF, so getting an answer at all proves the stub closed after the 400.
	if got := rawExchange(t, s.Addr(), "GET /redfish/v1\r\n\r\n"); string(got) != refused {
		t.Fatalf("bad request line = %q, want %q", got, refused)
	}
	if got := rawExchange(t, s.Addr(), "GET /redfish/v1 HTTP/1.1\r\nBad Header\r\n\r\n"); string(got) != refused {
		t.Fatalf("bad header = %q, want %q", got, refused)
	}
	want := []stubbmc.Req{{"", ""}, {"GET", "/redfish/v1"}}
	if err := s.WaitLog(func(l []stubbmc.Entry) bool { return stubbmc.Exactly(l, want) == nil }, failsafe); err != nil {
		t.Fatalf("each refused request is logged as far as it was read: %v", err)
	}
}

func TestConcurrentRequests(t *testing.T) {
	// Capture and the proxy drive the stub from many connections; run under -race (make race).
	s, _ := start(t, concurrentScript())
	const n = 20
	bodies := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { bodies[i], errs[i] = fetchBody(s.Addr(), get("/redfish/v1/Hit")) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	count := map[string]int{}
	for _, b := range bodies {
		count[b]++
	}
	if count["tenth"] != 1 || count["hit"] != n-1 {
		t.Fatalf("answers = %v, want one tenth and %d hit", count, n-1)
	}
	ids := map[int]bool{}
	for _, e := range s.Log() {
		ids[e.ConnID] = true
	}
	if len(s.Log()) != n || len(ids) != n {
		t.Fatalf("log has %d entries on %d connections, want %d on %d", len(s.Log()), len(ids), n, n)
	}
}

// fetchBody returns errors because t.Fatal is not allowed off the test goroutine.
func fetchBody(addr, req string) (string, error) {
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: failsafe}, "tcp", addr, insecure)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(failsafe))
	if _, err := io.WriteString(c, req); err != nil {
		return "", err
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}
