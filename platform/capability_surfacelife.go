// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"time"

	"github.com/sineferro/roost/internal/fault"
)

// The states a surface's trigger may cause, and the bounds on a surface's life.
var surfaceStates = []string{"stuck", "crashed", "restarting", "stale"}

const (
	maxSurfaceTriggers = 8
	maxSurfaceCount    = 1 << 16
	maxSurfaceRestart  = time.Hour
	// MaxSurfaceFor is the longest a surface's state may be set to last.
	MaxSurfaceFor = 24 * time.Hour
)

// SurfaceLife gives each surface the exposing controller serves a life of its own, apart from the controller's: it may
// be stuck, crashed, restarting or stale, by an act of the operator or by a trigger of its own load. A surface is named
// by its protocol.
type SurfaceLife struct {
	// Redfish is the life of the controller's Redfish service.
	Redfish *Surface `yaml:"redfish,omitempty"`
	// IPMI is the life of the IPMI over LAN that the controller's set states. Every whole number under it, as requests,
	// connections and sessions, is held to the forms of an event-log number.
	IPMI *Surface `yaml:"ipmi,omitempty"`
}

func (s *SurfaceLife) check() error {
	return cmp.Or(refuse(s.Redfish == nil && s.IPMI == nil, "", "no surface: it has redfish or ipmi"),
		fault.Under(s.Redfish.check(false), "redfish"), fault.Under(s.IPMI.check(true), "ipmi"))
}

// Surface is one surface's life.
type Surface struct {
	// Restart is how long a surface takes to come back after a crash: over zero and at most an hour, with no default.
	Restart time.Duration `yaml:"restart"`
	// Triggers are tried in order while the surface is up, and the first to fire wins; at most 8.
	Triggers []SurfaceTrigger `yaml:"triggers,omitempty"`
}

// SurfaceTrigger puts a surface in a state when a load holds.
type SurfaceTrigger struct {
	// When is the load that fires the trigger.
	When *SurfaceWhen `yaml:"when"`
	// State is the state the surface goes to.
	State string `yaml:"state"`
	// For ends the state, after which a stuck or crashed surface restarts and a stale one catches up: over zero and at
	// most a day, and never with restarting, which the surface's `restart` ends. Without it the state holds until the
	// operator or a reset of the controller ends it.
	For *time.Duration `yaml:"for,omitempty"`
}

// The caps of what a surface holds open where a profile gives none, connections of Redfish and sessions of IPMI, and the most
// connections that a profile may raise the first to.
const (
	DefaultConns    = 256
	MaxConns        = 1 << 16
	DefaultSessions = 15
)

// SurfaceWhen is the load that fires a trigger: exactly one of Requests with Within, Connections or Sessions, each written and
// not zero. Connections are Redfish's and Sessions IPMI's.
type SurfaceWhen struct {
	// Requests fires on the request that makes more than this many within the trailing Within of node time: from 1 to
	// 65536. Over IPMI the messages of a login, a ping and what is dropped are no requests.
	Requests *int `yaml:"requests,omitempty"`
	// Within is the window of Requests: over zero and at most an hour.
	Within *time.Duration `yaml:"within,omitempty"`
	// Connections fires when an accepted connection makes more than this many open at once: from 1 to 65536, and below
	// the connection cap of the controller's family.
	Connections *int `yaml:"connections,omitempty"`
	// Sessions fires when a login over IPMI makes more than this many sessions open at once: from 1, and below the session
	// cap of the controller's family, which is at most 63.
	Sessions *int `yaml:"sessions,omitempty"`
}

// Open is how many may be open at once, of Connections or of Sessions, nil for a load of requests.
func (w *SurfaceWhen) Open() *int { return cmp.Or(w.Connections, w.Sessions) }

// The causes that a time is refused for.
const (
	noHour = "not over zero and at most an hour"
	noDay  = "not over zero and at most a day"
)

// check holds the surface to its form; sessions says whether it is one that holds sessions rather than connections.
func (s *Surface) check(sessions bool) error {
	if s == nil {
		return nil
	}
	return cmp.Or(refuse(s.Restart <= 0 || s.Restart > maxSurfaceRestart, "/restart", noHour),
		refuse(len(s.Triggers) > maxSurfaceTriggers, "/triggers", "more than 8 items"),
		fault.Each("triggers", s.Triggers, func(t SurfaceTrigger) error {
			return cmp.Or(t.When.check(sessions), word("/state", t.State, surfaceStates),
				refuse(t.For != nil && t.State == "restarting", "/for",
					"given with restarting, which the surface's restart ends"),
				refuse(t.For != nil && (*t.For <= 0 || *t.For > MaxSurfaceFor), "/for", noDay))
		}))
}

func (w *SurfaceWhen) check(sessions bool) error {
	const outside = "outside 1 to 65536"
	inCount := func(n *int) bool { return n == nil || *n >= 1 && *n <= maxSurfaceCount }
	if w == nil {
		return refuse(true, "/when", "left out")
	}
	return fault.Under(cmp.Or(
		refuse(w.Connections != nil && sessions, "/connections", "given of a surface that holds sessions"),
		refuse(w.Sessions != nil && !sessions, "/sessions", "given of a surface that holds connections"),
		refuse(w.Open() != nil && (w.Requests != nil || w.Within != nil), "", "more than one load"),
		refuse(!inCount(w.Connections), "/connections", outside), refuse(!inCount(w.Sessions), "/sessions", outside),
		refuse(w.Open() == nil && w.Requests == nil, "", "no load"),
		refuse(w.Open() == nil && w.Within == nil, "/within", "left out, beside requests"),
		refuse(!inCount(w.Requests), "/requests", outside),
		refuse(w.Within != nil && (*w.Within <= 0 || *w.Within > time.Hour), "/within", noHour)), "when")
}
