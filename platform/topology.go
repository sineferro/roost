// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// Topology is the node's controllers and their joins.
type Topology struct {
	Header      `yaml:",inline"`
	Controllers map[string]Controller `yaml:"controllers"`
	Joins       []Join                `yaml:"joins"`
}

// Controller is one controller, keyed by its id. A controller exposed on no network is seen only through a
// join, and has no family of its own: the exposing controller's family says how it answers. Levels are its firmware
// levels, oldest first: the only order levels have.
type Controller struct {
	Family  string   `yaml:"family,omitempty"`
	Exposed []string `yaml:"exposed"`
	Levels  []string `yaml:"levels"`
}

// JoinMode is how a join reaches the controller behind it.
type JoinMode string

// Redirect is the one join mode: the exposing controller redirects a path to the controller behind it.
const Redirect JoinMode = "redirect"

// Readiness is when a join's relayed controller answers: once the host has booted, or always.
type Readiness string

// The readiness words of a join.
const (
	HostBootComplete Readiness = "host-boot-complete"
	Always           Readiness = "always"
)

// Join is how one controller reaches another.
type Join struct {
	From      string    `yaml:"from"`
	To        string    `yaml:"to"`
	Mode      JoinMode  `yaml:"mode"`
	Readiness Readiness `yaml:"readiness"`
}

// Bundle assigns a level to every controller and a version to each component firmware, keyed by
// "<kind>[/<class>].<firmware>".
type Bundle struct {
	Header      `yaml:",inline"`
	Controllers map[string]string `yaml:"controllers"`
	Components  map[string]string `yaml:"components"`
}

var (
	joinModes   = []JoinMode{Redirect}
	readinesses = []Readiness{HostBootComplete, Always}
	// exposedWords are the networks a controller may be exposed on.
	exposedWords = []string{"oob"}
)

const topologyFile = "topology.yaml"

func checkTopology(t *Topology) error {
	if len(t.Controllers) == 0 {
		return refusal(topologyFile, ErrMalformed, "/controllers: no controllers")
	}
	if err := fault.Values("controllers", t.Controllers, func(id string, c Controller) error {
		return cmp.Or(refuse(!naming.Valid(id), "", "a controller whose name is no id"),
			refuse(len(c.Levels) == 0, "/levels", "no level"),
			refuse(c.Family == "" && len(c.Exposed) > 0, "/family", "left out of a controller that is exposed"),
			refuse(c.Family != "" && len(c.Exposed) == 0, "/family", "given of a controller that is not exposed"),
			fault.Each("exposed", c.Exposed, func(w string) error { return word("", w, exposedWords) }),
			fault.Each("levels", c.Levels, func(l string) error {
				return refuse(!naming.Valid(l), "",
					"a level that is not an id")
			}),
			once("levels", c.Levels))
	}); err != nil {
		return refusedBy(topologyFile, err)
	}
	for _, c := range slices.Sorted(maps.Keys(t.Controllers)) {
		if len(t.Controllers[c].Exposed) == 0 && !slices.ContainsFunc(t.Joins, func(j Join) bool { return j.To == c }) {
			return refusal(topologyFile, ErrReference, "/controllers/"+c+": a controller exposed nowhere and joined by none")
		}
	}
	joined := map[string]bool{}
	for i, j := range t.Joins {
		at := "/joins/" + strconv.Itoa(i)
		if err := cmp.Or(word("/mode", j.Mode, joinModes), word("/readiness", j.Readiness, readinesses)); err != nil {
			return refusedBy(topologyFile, fault.Below(err, at))
		}
		_, from := t.Controllers[j.From]
		_, to := t.Controllers[j.To]
		if !from || !to || j.From == j.To {
			return refusal(topologyFile, ErrReference, at+": a join between controllers that are not two of its own")
		}
		if joined[j.To] {
			return refusal(topologyFile, ErrReference, at+"/to: a controller joined more than once")
		}
		joined[j.To] = true
		if len(t.Controllers[j.From].Exposed) == 0 || len(t.Controllers[j.To].Exposed) > 0 {
			return refusal(topologyFile, ErrReference, at+": a join that is not from an exposed controller to an unexposed one")
		}
	}
	return nil
}

func checkBundle(name string, b *Bundle, t *Topology) error {
	for _, c := range slices.Sorted(maps.Keys(b.Controllers)) {
		level, at := b.Controllers[c], "/controllers/"+fault.Key(c)
		if !naming.Valid(level) {
			return refusal(name, ErrMalformed, at+": a level that is not an id")
		}
		ctl, ok := t.Controllers[c]
		switch {
		case !ok:
			return refusal(name, ErrReference, at+": a controller the topology does not list")
		case !slices.Contains(ctl.Levels, level):
			return refusal(name, ErrReference, at+": a level the topology does not list")
		}
	}
	for _, c := range slices.Sorted(maps.Keys(t.Controllers)) {
		if _, ok := b.Controllers[c]; !ok {
			return refusal(name, ErrReference, "/controllers: no level for controller "+c)
		}
	}
	return nil
}
