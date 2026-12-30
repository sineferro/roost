// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"cmp"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
)

// hostLines is a capture's lines of a first run that read the Systems collection of n members and each member, its
// body padded by pad bytes, before and after a crawl line; and the writer holding them.
func hostLines(t *testing.T, n, pad int) (*capdir.Writer, []capdir.Request) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w, err := capdir.Create(t.TempDir(), marker.Capture,
		capdir.Capture{Tool: "x", Start: now, End: now, Logout: "none", Pass2: "none"})
	if err != nil {
		t.Fatal(err)
	}
	var lines []capdir.Request
	add := func(phase capdir.Phase, url, body string) {
		hs := [][2]string{{"Content-Type", "application/json"}}
		r := capdir.Request{Seq: len(lines) + 1, Phase: phase, Method: "GET", URL: url, Status: 200, Reason: "OK",
			ReqHeaders: [][2]string{}, RespHeaders: hs}
		if r.Body, err = w.Body(r.Seq, hs, strings.NewReader(body)); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, r)
	}
	var members []string
	for i := range n {
		members = append(members, fmt.Sprintf(`{"@odata.id":"%s/%d"}`, defaultSystems, i))
	}
	add("host", defaultSystems, `{"Members":[`+strings.Join(members, ",")+`]}`)
	system := func(i int) string {
		return fmt.Sprintf(`{"PowerState":"On","Name":"RELAY_%d","Pad":"%s"}`, i, strings.Repeat("x", pad))
	}
	for i := range n {
		add("host", fmt.Sprintf("%s/%d", defaultSystems, i), system(i))
	}
	add("crawl", "/redfish/v1/Chassis", `{}`)
	for i := range n {
		add("host", fmt.Sprintf("%s/%d", defaultSystems, i), system(i))
	}
	return w, lines
}

// The host phase takes no more of the Systems collection than capture.json has room for, and the log tells of what it left:
// members past maxSystems, a path or a PowerState too long.
func TestSystemsBounded(t *testing.T) {
	path := func(n int) string { return defaultSystems + "/" + strings.Repeat("s", n-len(defaultSystems)-1) }
	const on = `{"PowerState":"On"}`
	for name, c := range map[string]struct {
		members []string // with no path, its number in the collection
		body    string
		want    map[string]string // of the last members
		kept    int
		told    bool
	}{
		"as many as are taken": {members: make([]string, maxSystems), body: on, kept: maxSystems,
			want: map[string]string{fmt.Sprint(defaultSystems, "/", maxSystems-1): "On"}},
		"one more": {members: make([]string, maxSystems+1), body: on, kept: maxSystems, told: true,
			want: map[string]string{fmt.Sprint(defaultSystems, "/", maxSystems-1): "On"}},
		"the longest path": {members: []string{path(maxSystemPath)}, body: on, kept: 1,
			want: map[string]string{path(maxSystemPath): "On"}},
		"a longer path": {members: []string{path(maxSystemPath + 1), ""}, body: on, kept: 1, told: true,
			want: map[string]string{defaultSystems + "/1": "On"}},
		"the longest PowerState": {members: []string{""}, kept: 1,
			body: `{"PowerState":"` + strings.Repeat("p", maxPowerState) + `"}`,
			want: map[string]string{defaultSystems + "/0": strings.Repeat("p", maxPowerState)}},
		"a longer PowerState": {members: []string{""}, kept: 1,
			body: `{"PowerState":"` + strings.Repeat("p", maxPowerState+1) + `"}`,
			told: true, want: map[string]string{defaultSystems + "/0": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			s := &state{r: &Run{Limits: Limits{MaxBody: 64 << 20, MaxLinks: 100000, MaxLinkBytes: 64 << 20},
				Log: slog.New(slog.NewTextHandler(&log, nil))}}
			read := func(body string) *reply { return &reply{resp: &wire.Response{Status: 200, Body: []byte(body)}} }
			var members []string
			done := map[string]*reply{}
			for i, m := range c.members {
				m = cmp.Or(m, fmt.Sprint(defaultSystems, "/", i))
				members, done[m] = append(members, `{"@odata.id":"`+m+`"}`), read(c.body)
			}
			ids, _ := s.members(t.Context(), read(`{"Members":[`+strings.Join(members, ",")+`]}`))
			states, _, _ := s.powerStates(t.Context(), ids, done)
			if len(states) != c.kept {
				t.Errorf("%d systems are kept, want %d", len(states), c.kept)
			}
			for id, want := range c.want {
				if got, ok := states[id]; !ok || got != want {
					t.Errorf("a path of %d bytes has the state %q, %v; want %q", len(id), got, ok, want)
				}
			}
			if told := strings.Contains(log.String(), "level=WARN"); told != c.told {
				t.Errorf("the log tells of something left out: %v, want %v", told, c.told)
			}
		})
	}
}

// The most the host phase and the caps take, each byte of it escaped, leaves capture.json within what a reader takes.
func TestHostStateFits(t *testing.T) {
	w, _ := hostLines(t, 0, 0)
	most := map[string]string{}
	for i := range maxSystems {
		most[string(rune('a'+i%26))+strings.Repeat("\x01", maxSystemPath-1-i/26)] = strings.Repeat("\x01", maxPowerState)
	}
	caps := slices.Repeat([]capdir.Cap{{Collection: strings.Repeat("\x01", 100), Pages: 1}}, 1000)
	told := boundedCaps(caps)
	if n := len(told); n == 0 || n == len(caps) || len(boundedCaps(caps[:n])) != n {
		t.Fatalf("%d of %d collections are told", n, len(caps))
	}
	now, same := time.Unix(0, 0).UTC(), false
	c := capdir.Capture{Tool: "x", Start: now, End: now, Logout: "none", Pass2: "none", Caps: told,
		HostState: capdir.HostState{Start: most, End: most, Changed: &same}}
	if err := w.Close(c); err != nil || len(most) != maxSystems {
		t.Errorf("%d systems: %v", len(most), err)
	}
}

// A run that names no relay takes none, whatever its systems are called.
func TestNoRelayNamed(t *testing.T) {
	w, lines := hostLines(t, 3, 0)
	s := &state{r: &Run{Limits: Limits{MaxBody: 64 << 20, MaxLinks: 1000, MaxLinkBytes: 1 << 20}}, w: w}
	p, err := s.byStep(lines)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := s.members(t.Context(), p.members)
	if states, relays, _ := s.powerStates(t.Context(), ids, p.startHost); len(states) != 3 || len(relays) != 0 {
		t.Errorf("states %v, relays %v; want three systems and no relay", states, relays)
	}
}
