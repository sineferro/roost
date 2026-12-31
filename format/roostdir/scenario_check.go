// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"fmt"
	"maps"
	"slices"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/yamlfile"
)

// seen is what a check of the scenarios needs of a machine: its name, family, platform tree and what it offers a case,
// and the bundles of its tree.
type seen struct {
	name, family, platform string
	offers, switches       []string
	bundles                []string
	starts                 []string // the bundles the scenarios it runs start it on
}

// Bundles are the names of the bundles of a platform tree of the roost.
func (r *Roost) Bundles(platform string) ([]string, error) {
	dir := platforms + "/" + platform
	tree, err := r.root.OpenRoot(dir)
	if err != nil {
		return nil, refused(dir, yamlfile.ErrRead)
	}
	defer tree.Close()
	return entries(tree, "bundles", dir+"/bundles", maxBundles, false)
}

// runs says whether the machine offers every need of the scenario, and its family every role.
func (m *seen) runs(s *scenariofile.Scenario, table profile.Table) bool {
	return s.Applies(m.offers, table.Rules[m.family].Roles)
}

// atStart is the place of the bundle a scenario starts on.
const atStart = "/start/bundle"

// reaches are the bundles the scenario starts the machine on, from its start and its bundle steps, and the place of the
// first that is not the machine's, "" where its tree has each. A bundle a step names with parameters is the one they
// make, and a placeholder that names something the check cannot know is not the machine's.
func (m *seen) reaches(start *scenariofile.Start, steps []scenariofile.Step,
	with map[string]scenariofile.Param) ([]string, string) {
	var out []string
	if start != nil {
		if !slices.Contains(m.bundles, start.Bundle) {
			return nil, atStart
		}
		out = append(out, start.Bundle)
	}
	for i, st := range steps {
		if st.Bundle == nil {
			continue
		}
		named, known := scenariofile.Substitute(st.Bundle.Bundle, with)
		if !known || !slices.Contains(m.bundles, named) {
			return nil, fmt.Sprintf("/steps/%d/bundle", i)
		}
		out = append(out, named)
	}
	return out, ""
}

// levels says whether s makes the level act, as a step, as an entry or as the act a step's schedule-add holds: a node
// with no platform tree has no level act.
func levels(s *scenariofile.Scenario) bool {
	for _, st := range s.Steps {
		o := st.Operator
		if o != nil && (o.Act == scenariofile.ActLevel ||
			o.Act == scenariofile.ActScheduleAdd && adds(o.Body, scenariofile.ActLevel)) {
			return true
		}
	}
	return slices.ContainsFunc(s.Schedule, func(e scenariofile.ScheduleEntry) bool { return e.Act == scenariofile.ActLevel })
}

// adds says whether body, a schedule-add's, holds act.
func adds(body scenariofile.Doc, act string) bool {
	o, _ := body.V.(machinefile.Object)
	return slices.ContainsFunc(o, func(m machinefile.Member) bool { return m.Name == "act" && m.Value == act })
}

// knows says whether some family of the table has the role.
func knows(table profile.Table, role string) bool {
	for _, rules := range table.Rules {
		if _, ok := rules.Roles[role]; ok {
			return true
		}
	}
	return false
}

// checkScenarios reads each scenario of the roost and checks it against the roost's machines, families and tools: its roles
// are some family's, the machines it names are the roost's, a bundle or switch it names is the tree's or the machine's
// of each machine that would run it, each tool it runs is the roost's and is used as its file allows, and each golden it
// names is one the roost holds. What a scenario gives to nobody is a notice, and so is a machine that it cannot start, as
// the tree has several bundles and the scenario names none.
func (r *Roost) checkScenarios(table profile.Table, ms []*seen, held map[string]*toolfile.Tool,
	named []string) (kept []*scenarioActs, notices []string, err error) {
	err = r.EachScenario(func(name string, s *scenariofile.Scenario) error {
		file := scenarios + "/" + name + ".yaml"
		acts := &scenarioActs{file: file, s: s}
		if err := checkGolden(file, s, named); err != nil {
			return err
		}
		for i, st := range s.Steps {
			if st.Client != nil && st.Client.Tool != "" {
				if err := usesTool(held[st.Client.Tool], st.Client); err != nil {
					return refused(file, placed(err, "/steps/%d/client", i))
				}
			}
		}
		for i, role := range s.Roles {
			if !knows(table, role) {
				return refused(file, placed(ErrNoRole, "/roles/%d", i))
			}
		}
		for _, n := range slices.Sorted(maps.Keys(s.Machines)) {
			if !slices.ContainsFunc(ms, func(m *seen) bool { return m.name == n }) {
				return refused(file, placed(ErrNoMachine, "/machines/%s", n))
			}
		}
		var startless []string
		for _, m := range ms {
			if !m.runs(s, table) {
				continue
			}
			if m.platform == "" && levels(s) {
				return refused(file, placed(ErrNoLevel, "machine %s", m.name))
			}
			start, by, with := s.Start, "", s.With
			if o := s.Machines[m.name]; o.Start != nil || o.With != nil {
				if o.Start != nil {
					start, by = o.Start, "/machines/"+m.name
				}
				with = maps.Clone(s.With)
				maps.Copy(with, o.With)
			}
			bundles, lacks := m.reaches(start, s.Steps, with)
			if lacks == atStart {
				lacks = by + lacks
			}
			if lacks != "" {
				return refused(file, placed(ErrNoBundle, "%s, for machine %s", lacks, m.name))
			}
			if start == nil && len(m.bundles) > 1 {
				startless = append(startless, m.name)
			}
			m.starts = append(m.starts, bundles...)
			acts.runs = append(acts.runs, actRun{m.name, with, table.Rules[m.family].Roles})
		}
		notices = append(notices, idle(file, s, ms, table)...)
		if n := len(startless); n > 0 {
			on := "machine " + startless[0]
			if n > 1 {
				on += fmt.Sprintf(" and %d more", n-1)
			}
			notices = append(notices, file+" has no start for "+on+", of a platform tree of several bundles, so it fails there")
		}
		if len(acts.runs) == 0 {
			acts.runs = []actRun{{with: s.With}}
		}
		kept = append(kept, acts)
		return nil
	})
	return kept, notices, err
}

// idle names what of the scenario in file no machine of ms takes up: the scenario whole, or what it gives by a machine's
// name. A roost that has no machine yet is told nothing.
func idle(file string, s *scenariofile.Scenario, ms []*seen, table profile.Table) (notices []string) {
	unmet := func(m *seen) bool { return !m.runs(s, table) }
	if len(ms) > 0 && !slices.ContainsFunc(ms, func(m *seen) bool { return !unmet(m) }) {
		return []string{file + " is run by no machine of the roost, as none has all of its needs and roles"}
	}
	for _, m := range ms {
		if _, given := s.Machines[m.name]; given && unmet(m) {
			notices = append(notices, file+" gives /machines/"+m.name+", which does not run it, as it has not all "+
				"of its needs and roles")
		}
	}
	return notices
}

// usesTool holds a step that runs the roost's tool t, nil where it has none, to what the tool's file allows: an
// authentication it has, a body only where it has a place for one, and of an answer only what its output can give: a
// text tool has no JSON to judge or keep, and a tool has no Redfish status.
func usesTool(t *toolfile.Tool, c *scenariofile.Client) error {
	if t == nil {
		return ErrNoTool
	}
	if _, ok := t.Run.Auth[c.Auth]; !ok || c.Data.Set && !slices.Contains(t.Run.Argv, "{data}") {
		return ErrToolUse
	}
	text := t.Output == "text"
	if e := c.Expect; e != nil && (e.Status != nil ||
		text && (len(e.At) > 0 || e.Captured != nil && e.Captured.JSON != scenariofile.PathRef{})) {
		return ErrToolUse
	}
	if text && len(c.Save) > 0 {
		return ErrToolUse
	}
	return nil
}
