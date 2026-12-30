// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/testing/stubbmc"
)

func TestTiming(t *testing.T) {
	t.Parallel()
	t.Run("T-STUB-003", func(t *testing.T) {
		s, d := start(t, timingScript())

		c := dial(t, s.Addr())
		send(t, c, get("/redfish/v1/Delayed"))
		edge(t, d, c, 30*time.Second, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")

		c = dial(t, s.Addr())
		send(t, c, get("/redfish/v1/Trickled"))
		want := "HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabcd"
		if got := readN(t, c, len(want)); got != want {
			t.Fatalf("head and first piece: %q, want %q", got, want)
		}
		edge(t, d, c, time.Second, "efgh")
		edge(t, d, c, time.Second, "ij")

		c = dial(t, s.Addr())
		send(t, c, get("/redfish/v1/SlowStart"))
		edge(t, d, c, 2*time.Second, "HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\nabc")
		edge(t, d, c, time.Second, "def") // the delay is not paid again before later pieces

		c = dial(t, s.Addr())
		send(t, c, get("/redfish/v1/Stalled"))
		waitLog(t, s, 4)
		d.Advance(time.Hour)
		quiet(t, c, "a stall, a driven hour later")
	})
}

func TestAbandonedWait(t *testing.T) {
	s, d := start(t, timingScript())
	c := dial(t, s.Addr())
	send(t, c, get("/redfish/v1/Delayed"))
	armed(t, d, 1)
	c.Close()
	// The stub logs the close once the connection's handler has returned, and with it the delay it held.
	if err := s.WaitEvents(func(es []stubbmc.ConnEvent) bool {
		return slices.ContainsFunc(es, func(e stubbmc.ConnEvent) bool {
			return e.Kind == stubbmc.EventClose && e.By == stubbmc.SideClient
		})
	}, failsafe); err != nil {
		t.Fatal(err)
	}
	if n := d.Waiters(); n != 0 {
		t.Fatalf("%d timers pending after the client hung up, want the delay's stopped", n)
	}
}

func TestRawAnswers(t *testing.T) {
	t.Parallel()
	t.Run("an alert or a clean close answers the hello, by accept order", func(t *testing.T) {
		s := startScript(t, &stubbmc.Script{Connections: []stubbmc.ConnRule{{Ordinal: 1, Fault: stubbmc.ConnTLSAlert},
			{Ordinal: 2, Fault: stubbmc.ConnCloseInHandshake}}}, clock.NewDriven(epoch))
		var op *net.OpError
		if err := dialErr(s.Addr(), failsafe); !errors.As(err, &op) || op.Op != "remote error" ||
			!strings.Contains(err.Error(), "handshake failure") {
			t.Errorf("first connection: %v, want a handshake_failure alert", err)
		}
		if err := dialErr(s.Addr(), failsafe); !errors.Is(err, io.EOF) {
			t.Errorf("second connection: %v, want the stream to end in the handshake", err)
		}
		if err := dialErr(s.Addr(), failsafe); err != nil {
			t.Errorf("third connection: %v, want it served", err)
		}
	})

	t.Run("the bytes go out as given, and the connection ends as scripted", func(t *testing.T) {
		const answer = "HTTP/1.1 200 \xff\r\nContent-Length: 2\r\n\r\nok"
		ends := []stubbmc.RawEnd{stubbmc.RawKeep, stubbmc.RawClose, stubbmc.RawReset, stubbmc.RawHang, stubbmc.RawEndless}
		var rules []stubbmc.Rule
		for _, end := range ends {
			rules = append(rules, stubbmc.Rule{Match: stubbmc.Match{Path: "/" + string(end)},
				Raw: &stubbmc.Raw{Bytes: []byte(answer), End: end}})
		}
		s := startScript(t, &stubbmc.Script{Rules: rules}, clock.NewDriven(epoch))
		// No Connection: close, so whatever ends a connection is the raw answer's end.
		ask := func(end stubbmc.RawEnd) string { return "GET /" + string(end) + " HTTP/1.1\r\nHost: stub\r\n\r\n" }

		c := dial(t, s.Addr())
		send(t, c, ask(stubbmc.RawKeep)+ask(stubbmc.RawKeep))
		if got := readN(t, c, 2*len(answer)); got != answer+answer {
			t.Errorf("keep: %q, want the answer twice on one connection", got)
		}
		quiet(t, c, "keep, after both answers")

		c = dial(t, s.Addr())
		send(t, c, ask(stubbmc.RawClose)+ask(stubbmc.RawKeep))
		if got, err := io.ReadAll(c); err != nil || string(got) != answer {
			t.Errorf("close: %q, %v; want the answer once, then the end of the stream", got, err)
		}

		c = dial(t, s.Addr())
		send(t, c, ask(stubbmc.RawReset))
		if got, err := io.ReadAll(c); !errors.Is(err, syscall.ECONNRESET) || string(got) != answer {
			t.Errorf("reset: %q, %v; want the answer, then a reset", got, err)
		}

		c = dial(t, s.Addr())
		send(t, c, ask(stubbmc.RawHang))
		if got := readN(t, c, len(answer)); got != answer {
			t.Errorf("hang: %q, want the answer", got)
		}
		quiet(t, c, "hang, after the answer")

		c = dial(t, s.Addr())
		send(t, c, ask(stubbmc.RawEndless))
		if got := readN(t, c, 3*len(answer)); got != strings.Repeat(answer, 3) {
			t.Errorf("endless: %q, want the answer again and again", got)
		}
		c.Close()
		if err := s.WaitEvents(func(events []stubbmc.ConnEvent) bool {
			last := events[len(events)-1]
			return last.Kind == stubbmc.EventClose && last.By == stubbmc.SideClient
		}, failsafe); err != nil {
			t.Errorf("endless, the client gone: %v; want the stub to stop and log the client's close", err)
		}
	})
}

// countedFires is the real clock that reports each AfterFunc it has run, so a test waits for them to.
type countedFires struct {
	clock.Clock
	ran chan struct{}
}

func (c *countedFires) AfterFunc(d time.Duration, f func()) clock.Timer {
	return c.Clock.AfterFunc(d, func() {
		f()
		c.ran <- struct{}{}
	})
}

func TestProtocolResponses(t *testing.T) {
	t.Parallel()
	t.Run("T-STUB-208", func(t *testing.T) {
		s, d := start(t, protocolScript())
		for path, want := range map[string]string{
			"/redfish/v1/Busy": "HTTP/1.1 503 Service Unavailable\r\nRetry-After: 120\r\nContent-Length: 0\r\n\r\n",
			"/redfish/v1/BusyUntil": "HTTP/1.1 503 Service Unavailable\r\nRetry-After: Wed, 21 Oct 2026 07:28:00 GMT\r\n" +
				"Content-Length: 0\r\n\r\n",
			"/redfish/v1/Throttled": "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 5\r\nContent-Length: 0\r\n\r\n",
			"/redfish/v1/Html": "HTTP/1.1 500 Internal Server Error\r\nContent-Type: text/html\r\n" +
				"Content-Length: 16\r\n\r\n<html>err</html>",
			"/redfish/v1/Plain": "HTTP/1.1 400 Bad Request\r\nContent-Type: text/plain\r\nContent-Length: 3\r\n\r\nbad",
			"/redfish/v1/Empty": "HTTP/1.1 500 Internal Server Error\r\nContent-Length: 0\r\n\r\n",
			"/redfish/v1/Old": "HTTP/1.1 301 Moved Permanently\r\nLocation: /redfish/v1/Systems\r\n" +
				"Content-Length: 0\r\n\r\n",
		} {
			if got := rawExchange(t, s.Addr(), get(path)); string(got) != want {
				t.Errorf("GET %s = %q, want %q", path, got, want)
			}
		}

		const notModified = "HTTP/1.1 304 Not Modified\r\nETag: \"1\"\r\n\r\n"
		systems := mockupFile(t, "/redfish/v1/Systems")
		for _, c := range []struct {
			name    string
			headers []string
			matched bool
		}{
			{"both headers", []string{`If-None-Match: "1"`, "X-Probe: a"}, true},
			{"names in another case", []string{`if-none-match: "1"`, "x-probe: a"}, true},
			{"the match among duplicates", []string{`If-None-Match: "x"`, `If-None-Match: "1"`, "X-Probe: a"}, true},
			{"one header only", []string{`If-None-Match: "1"`}, false},
			{"a weak tag", []string{`If-None-Match: W/"1"`, "X-Probe: a"}, false},
			{"a value in another case", []string{`If-None-Match: "1"`, "X-Probe: A"}, false},
			{"a value that contains it", []string{`If-None-Match: "1"`, "X-Probe: ab"}, false},
		} {
			req := "GET /redfish/v1/Systems HTTP/1.1\r\nHost: stub\r\n" + strings.Join(c.headers, "\r\n") +
				"\r\nConnection: close\r\n\r\n"
			got := rawExchange(t, s.Addr(), req)
			if c.matched && string(got) != notModified {
				t.Errorf("%s: %q, want the 304", c.name, got)
			}
			if !c.matched && !bytes.HasSuffix(got, systems) {
				t.Errorf("%s: %q, want the tree's resource", c.name, got)
			}
		}

		probe := func(header string) string {
			_, body := exchange(t, s.Addr(),
				"GET /redfish/v1/Probe HTTP/1.1\r\nHost: stub\r\n"+header+"Connection: close\r\n\r\n")
			return string(body)
		}
		// Requests without the header do not count toward the header-matched ordinal.
		for i, c := range []struct{ header, want string }{
			{"", "probe"}, {"X-Probe: a\r\n", "probe"}, {"", "probe"}, {"X-Probe: a\r\n", "second"},
		} {
			if got := probe(c.header); got != c.want {
				t.Errorf("probe %d = %q, want %q", i+1, got, c.want)
			}
		}

		for i, want := range []int{202, 202, 200} {
			if code, _ := exchange(t, s.Addr(), get("/redfish/v1/TaskService/Tasks/1/Monitor")); code != want {
				t.Errorf("monitor poll %d = %d, want %d", i+1, code, want)
			}
		}

		c := dial(t, s.Addr())
		send(t, c, get("/redfish/v1/EventService/SSE"))
		want := "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n\r\ndata: x\n\n"
		if got := readN(t, c, len(want)); got != want {
			t.Fatalf("stream head and first event = %q, want %q", got, want)
		}
		for range 3 {
			edge(t, d, c, time.Second, "data: x\n\n")
			quiet(t, c, "after one event") // one event per interval, not more
		}
	})
}

func TestHangFault(t *testing.T) {
	t.Parallel()
	s, _ := start(t, hangScript())
	if code, _ := exchange(t, s.Addr(), get("/redfish/v1")); code != 200 {
		t.Fatalf("a request no fault matches = %d, want 200", code)
	}
	c := dial(t, s.Addr())
	send(t, c, "DELETE /redfish/v1/SessionService/Sessions/1 HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\n\r\n"+
		"GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\n\r\n")
	quiet(t, c, "after a hang")
	waitLog(t, s, 3)
	if err := stubbmc.Exactly(s.Log(),
		[]stubbmc.Req{{"GET", "/redfish/v1"}, {"DELETE", "/redfish/v1/SessionService/Sessions/1"},
			{"GET", "/redfish/v1"}}); err != nil {
		t.Fatalf("a request after the hang must still be logged: %v", err)
	}
	s.Close()
	if _, err := c.Read(make([]byte, 1)); err == nil || isTimeout(err) {
		t.Fatalf("Close did not end the hung connection (read: %v)", err)
	}
}

func TestScriptedFraming(t *testing.T) {
	s, _ := start(t, scriptedFramingScript())
	keepAlive := func(method, path string) string {
		return method + " " + path + " HTTP/1.1\r\nHost: stub\r\n\r\n"
	}
	// rawExchange reads to EOF, so each of these returning at all proves the stub closed.
	for path, want := range map[string]string{
		"/redfish/v1/NoLength":     "HTTP/1.1 200 OK\r\n\r\nabc",
		"/redfish/v1/Closing":      "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok",
		"/redfish/v1/ClosingFirst": "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: 2\r\n\r\nok",
	} {
		if got := rawExchange(t, s.Addr(), keepAlive("GET", path)); string(got) != want {
			t.Errorf("GET %s = %q, want %q and a close", path, got, want)
		}
	}
	c := dial(t, s.Addr())
	io.WriteString(c, keepAlive("GET", "/redfish/v1/Framed")+keepAlive("GET", "/redfish/v1/Framed"))
	br := bufio.NewReader(c)
	for i := 1; i <= 2; i++ {
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatalf("framed response %d on one connection: %v", i, err)
		}
		io.Copy(io.Discard, resp.Body)
	}
	head := request("HEAD", "/redfish/v1/Head", "")
	if got, want := rawExchange(t, s.Addr(), head), "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nbody"; string(got) != want {
		t.Errorf("scripted HEAD = %q, want the script's bytes, body included: %q", got, want)
	}
}
