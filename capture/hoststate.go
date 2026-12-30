// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/capdir"
)

// members lists the members of the Systems collection that the host phase takes, from done when an earlier run read it.
func (s *state) members(ctx context.Context, done *reply) ([]string, *stop) {
	rep, st := s.hostRead(ctx, call{target: s.systems}, done)
	if st != nil || !readBack(rep) {
		return nil, st
	}
	l := collection(rep.resp.Body, s.r.Limits)
	ids := l.ids
	if len(ids) < l.members {
		ids = append(ids, "") // the members it holds no id for, one key with no state
	}
	had := len(ids)
	ids = slices.DeleteFunc(ids, func(id string) bool { return len(id) > maxSystemPath })
	ids = ids[:min(len(ids), maxSystems)]
	if left := had - len(ids); left > 0 && s.r.Log != nil {
		s.r.Log.Warn("the BMC lists more systems, or longer paths of them, than the capture tells the power states of",
			"left_out", left, "most", maxSystems, "longest_path", maxSystemPath)
	}
	return ids, nil
}

// hostRead is the answer to c, a read of the host's state, or done, the one an earlier run had.
func (s *state) hostRead(ctx context.Context, c call, done *reply) (reply, *stop) {
	if done != nil {
		return *done, nil
	}
	c.phase, c.keep = capdir.PhaseHost, true
	return s.get(ctx, c)
}

// The bounds of what the host phase takes, far past the few systems a node holds and the words of a PowerState. However it
// is escaped, capture.json has room for it all twice, at the start and at the end.
const (
	maxSystems    = 256
	maxSystemPath = 256
	maxPowerState = 32
)

// powerState is the PowerState of a system's body, empty where it has none or one too long to be one, which long says.
func powerState(body []byte) (state string, long bool) {
	state = readStrict[struct{ PowerState string }](body).PowerState // a body without one leaves it empty
	if len(state) > maxPowerState {
		return "", true
	}
	return state, false
}

// hostFacts is a system's body cut to what powerStates reads of it, read as it reads them.
func hostFacts(body []byte) []byte {
	state, _ := powerState(body)
	out, _ := json.Marshal(struct{ PowerState, Name string }{state, nameOf(body)})
	return out
}

// powerStates reads each system's PowerState; one that does not answer 200 with one, or whose body is past --max-body, is
// empty. The relays are the systems whose Name holds the run's relay name. A system an earlier run
// read is taken from its line in done.
func (s *state) powerStates(ctx context.Context, systems []string, done map[string]*reply) (
	states map[string]string, relays []string, _ *stop) {
	states = map[string]string{}
	for _, id := range systems {
		states[id] = ""
		if !plainPath(id) {
			continue
		}
		rep, st := s.hostRead(ctx, call{target: id, from: s.systems}, done[id])
		if st != nil {
			return nil, nil, st
		}
		if readBack(rep) {
			var long bool
			if states[id], long = powerState(rep.resp.Body); long && s.r.Log != nil {
				s.r.Log.Warn("a system's PowerState is too long to be one, and is left empty", "longest", maxPowerState,
					"seq", rep.seq)
			}
			if s.r.Relay != "" && strings.Contains(nameOf(rep.resp.Body), s.r.Relay) {
				relays = append(relays, strings.TrimRight(id, "/")+"/")
			}
		}
	}
	return states, relays, nil
}
