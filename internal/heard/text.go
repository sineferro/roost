// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// states are the words of a state that a line shows: Redfish's, and those of this package.
var states = []string{
	"", Present, Given, NoReading, "OK", "Warning", "Critical", "Enabled", "Disabled", "StandbyOffline",
	"StandbySpare", "InTest", "Starting", "Absent", "UnavailableOffline", "Deferring", "Quiesced", "Updating",
	"Qualified", "Degraded", "On", "Off", "Paused", "PoweringOn", "PoweringOff", "LinkUp", "LinkDown", "NoLink", "Up",
	"Down",
}

func state(s string) string {
	if !slices.Contains(states, s) {
		s = "other"
	}
	return strconv.Quote(s)
}

// Text is r in lines, which hold places, as shown gives them, and counts, and no text of an entry.
func (r Result) Text(shown func(place string) string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "rest captures %d, entries %d in %d shapes, restless sensors %d\n", r.Rest.Captures, r.Rest.Entries,
		r.Rest.Shapes, len(r.Rest.Restless))
	for _, why := range r.Rest.Why {
		fmt.Fprintf(&out, "rest why - %s\n", why)
	}
	for _, at := range r.Rest.Restless {
		fmt.Fprintf(&out, "rest restless - %s\n", shown(at))
	}
	for _, at := range r.Irregular {
		fmt.Fprintf(&out, "rounds irregular - %s\n", shown(at))
	}
	if r.To != "" {
		fmt.Fprintf(&out, "held to %s\n", r.To)
	}
	for _, t := range r.Troubles {
		fmt.Fprintf(&out, "%s %s, rounds %d\n", t.ID, t.Verdict, t.Rounds)
		for _, why := range t.Why {
			fmt.Fprintf(&out, "%s why - %s\n", t.ID, why)
		}
		for _, f := range t.Followed {
			fmt.Fprintf(&out, "%s followed - %s\n", t.ID, shown(f.At))
		}
		for _, e := range t.Entries {
			fmt.Fprintf(&out, "%s entry %d %s\n", t.ID, e.Step, shown(e.Log))
		}
		for _, c := range t.Changes {
			fmt.Fprintf(&out, "%s change %d %s %s to %s\n", t.ID, c.Step, shown(c.At), state(c.Was), state(c.Is))
		}
		if t.Aside != (Aside{}) {
			fmt.Fprintf(&out, "%s aside - %d of chatter, %d not in every round\n", t.ID, t.Aside.Chatter, t.Aside.Once)
		}
		for _, f := range t.Held {
			fmt.Fprintf(&out, "%s %s\n", t.ID, f.text(shown))
		}
	}
	for _, id := range r.Untried {
		fmt.Fprintf(&out, "%s untried - the other series alone has it\n", id)
	}
	return out.String()
}
