// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"strings"
	"testing"
)

// A resume keeps of each system an earlier run read only what the host state is rebuilt from, so the bodies of every
// system are never held at once; the state rebuilt is the one the bodies give.
func TestResumeHoldsHostFacts(t *testing.T) {
	w, lines := hostLines(t, 3, 1<<20)
	s := &state{r: &Run{Relay: "RELAY_", Limits: Limits{MaxBody: 64 << 20, MaxLinks: 1000, MaxLinkBytes: 1 << 20}}, w: w}
	p, err := s.byStep(lines)
	if err != nil {
		t.Fatal(err)
	}
	for name, held := range map[string]map[string]*reply{"start": p.startHost, "end": p.endHost} {
		if len(held) != 3 {
			t.Fatalf("%s: %d systems, want 3", name, len(held))
		}
		for id, rep := range held {
			if rep.resp == nil || len(rep.resp.Body) > 256 {
				t.Errorf("%s %s: a body of %d bytes held, want what the state needs alone", name, id, len(rep.resp.Body))
			}
		}
		ids, _ := s.members(t.Context(), p.members)
		states, relays, _ := s.powerStates(t.Context(), ids, held)
		if len(states) != 3 || states[defaultSystems+"/1"] != "On" || len(relays) != 3 {
			t.Errorf("%s: states %v, relays %v; want each On and a relay", name, states, relays)
		}
	}
}

// A host line whose body cannot be read back refuses the resume.
func TestResumeHostUnreadable(t *testing.T) {
	w, lines := hostLines(t, 2, 16)
	lines[1].Body.SHA256 = strings.Repeat("0", 64)
	s := &state{r: &Run{Relay: "RELAY_", Limits: Limits{MaxBody: 64 << 20, MaxLinks: 1000, MaxLinkBytes: 1 << 20}}, w: w}
	if _, err := s.byStep(lines); err == nil {
		t.Error("a host body that cannot be read back was taken")
	}
}
