// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/testing/stubbmc"
)

func TestTreeDelay(t *testing.T) {
	t.Parallel()
	t.Run("T-STUB-217", func(t *testing.T) {
		const chassis = "/redfish/v1/Chassis/1U"
		t.Run("the schedule loads", func(t *testing.T) {
			sc := treeDelayScript()
			want := []stubbmc.DelayFrom{{From: 0, Delay: 0}, {From: 10 * time.Second, Delay: 2 * time.Second},
				{From: time.Minute, Delay: 0}}
			if !reflect.DeepEqual(sc.TreeDelay, want) {
				t.Fatalf("treeDelay = %+v, want %+v", sc.TreeDelay, want)
			}
		})

		t.Run("only tree answers inside the window are held, each until it is due", func(t *testing.T) {
			s, d := start(t, treeDelayScript())
			head := treeHead("application/json", mockupFile(t, chassis))
			to := func(at time.Duration) { d.Advance(at - d.Now().Sub(epoch)) }
			undelayed := func(when string) {
				t.Helper()
				c := dial(t, s.Addr())
				send(t, c, get(chassis))
				if got := readN(t, c, len(head)); got != head {
					t.Fatalf("%s: %q, want %q at once", when, got, head)
				}
			}

			undelayed("at 0s")
			to(10*time.Second - time.Nanosecond)
			undelayed("a nanosecond before 10s")
			to(10 * time.Second)
			c := dial(t, s.Addr())
			send(t, c, get(chassis))
			edge(t, d, c, 2*time.Second, head)

			ruled := dial(t, s.Addr())
			send(t, ruled, get("/redfish/v1/Ruled"))
			const ruledAnswer = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"
			if got := readN(t, ruled, len(ruledAnswer)); got != ruledAnswer {
				t.Fatalf("a rule's answer inside the window: %q, want %q at once", got, ruledAnswer)
			}
			login(t, s.Addr())
			for _, tc := range []struct{ what, req, status string }{
				{"the tree's 404", get("/redfish/v1/Nope"), "HTTP/1.1 404"},
				{"the tree's 405", request("POST", chassis, auth), "HTTP/1.1 405"},
				{"a HEAD", request("HEAD", chassis, auth), "HTTP/1.1 200"},
				{"the version object", get("/redfish"), "HTTP/1.1 200"},
			} {
				c := dial(t, s.Addr())
				send(t, c, tc.req)
				edge(t, d, c, 2*time.Second, tc.status)
			}
			refused := dial(t, s.Addr())
			send(t, refused, request("GET", chassis, ""))
			if got := readN(t, refused, len("HTTP/1.1 401")); got != "HTTP/1.1 401" {
				t.Fatalf("the stub's own 401 inside the window: %q, want it at once", got)
			}

			to(time.Minute - time.Nanosecond)
			late := dial(t, s.Addr())
			send(t, late, get(chassis))
			armed(t, d, 1)
			to(time.Minute)
			undelayed("at 60s")
			d.Advance(2*time.Second - 2*time.Nanosecond)
			quiet(t, late, "a nanosecond early")
			d.Advance(time.Nanosecond)
			if got := readN(t, late, len(head)); got != head {
				t.Fatalf("read a nanosecond before 60s, at its due time: %q, want %q", got, head)
			}
		})

		t.Run("the hold is the one due when the head is read, not when the body ends", func(t *testing.T) {
			s, d := start(t, treeDelayScript())
			d.Advance(10*time.Second - time.Nanosecond)
			c := dial(t, s.Addr())
			send(t, c, "POST "+chassis+" HTTP/1.1\r\nHost: stub\r\n"+auth+"\r\nContent-Length: 2\r\nConnection: close\r\n\r\na")
			waitLog(t, s, 1)
			d.Advance(time.Nanosecond)
			send(t, c, "b")
			if got := readN(t, c, len("HTTP/1.1 405")); got != "HTTP/1.1 405" {
				t.Fatalf("a body ending inside the window: %q, want the 405 at once", got)
			}
		})

		t.Run("a client that leaves while held gets no answer, is logged as closing, and leaves no timer", func(t *testing.T) {
			s, d := start(t, treeDelayScript())
			d.Advance(10 * time.Second)
			c := dial(t, s.Addr())
			send(t, c, get(chassis))
			armed(t, d, 1)
			// Leaving by its writing side alone, the client could still read an answer sent after all.
			if err := c.CloseWrite(); err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(c); len(got) != 0 || err != nil {
				t.Errorf("read %d bytes (%v) after leaving, want none", len(got), err)
			}
			if got := closed(t, s, 1); got[len(got)-1].By != stubbmc.SideClient || !got[len(got)-1].At.Equal(d.Now()) {
				t.Errorf("connection events %+v; want a close by the client at %v", got, d.Now())
			}
			if n := d.Waiters(); n != 0 {
				t.Errorf("%d timers pending once the client left", n)
			}
		})

		t.Run("nothing is held before the first step, which counts from Start", func(t *testing.T) {
			sc := &stubbmc.Script{Tree: tree, TreeDelay: []stubbmc.DelayFrom{{From: 5 * time.Second, Delay: 2 * time.Second}}}
			head := treeHead("application/json", mockupFile(t, "/redfish/v1/Chassis/1U"))
			d := clock.NewDriven(epoch)
			c := dial(t, startScript(t, sc, d).Addr())
			send(t, c, get("/redfish/v1/Chassis/1U"))
			if got := readN(t, c, len(head)); got != head {
				t.Fatalf("before the first step: %q, want %q at once", got, head)
			}
			d = clock.NewDriven(epoch)
			s := startScript(t, sc, d)
			d.Advance(6 * time.Second)
			c = dial(t, s.Addr())
			send(t, c, get("/redfish/v1/Chassis/1U"))
			edge(t, d, c, 2*time.Second, head)
		})

		for name, c := range map[string]struct {
			delay  []stubbmc.DelayFrom
			reason string
		}{
			"a negative delay":        {[]stubbmc.DelayFrom{{Delay: -time.Second}}, `duration "-1s"`},
			"a negative from":         {[]stubbmc.DelayFrom{{From: -time.Second}}, `duration "-1s"`},
			"from values that repeat": {[]stubbmc.DelayFrom{{}, {}}, "do not rise"},
			"from values that fall":   {[]stubbmc.DelayFrom{{From: 10 * time.Second}, {From: 5 * time.Second}}, "do not rise"},
			"a later fall": {[]stubbmc.DelayFrom{{}, {From: 10 * time.Second}, {From: 5 * time.Second}},
				"do not rise"},
		} {
			t.Run("refuses "+name, func(t *testing.T) {
				s := stubbmc.New(&stubbmc.Script{TreeDelay: c.delay}, clock.NewDriven(epoch))
				err := s.Start()
				if err == nil {
					s.Close()
					t.Fatal("Start = nil, want a refusal")
				}
				for _, say := range []string{"treeDelay", c.reason} {
					if !strings.Contains(err.Error(), say) {
						t.Fatalf("Start = %v, want it to say %q", err, say)
					}
				}
			})
		}
	})
}

func TestAuthScope(t *testing.T) {
	t.Run("a script with no auth needs no credentials", func(t *testing.T) {
		s, _ := start(t, noAuthScript())
		code, body := exchange(t, s.Addr(), request("GET", "/redfish/v1/Systems", ""))
		if code != 200 || !bytes.Equal(body, mockupFile(t, "/redfish/v1/Systems")) {
			t.Fatalf("status %d, want 200 with the resource", code)
		}
	})
}
