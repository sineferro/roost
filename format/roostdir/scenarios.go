// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"slices"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/yamlfile"
)

// scenarios is the layout's directory of scenarios.
const scenarios = "scenarios"

// The limits on a roost's scenarios: the files, and the bytes of them all.
var maxScenarios, maxScenarioTotal = 1 << 10, 16 << 20

// The refusals of a scenario that the roost it is in does not hold, each naming the file and quoting nothing of it.
var (
	ErrNoRole    = errors.New("names a role no family has")
	ErrNoMachine = errors.New("names a machine the roost does not have")
	ErrNoBundle  = errors.New("names a bundle a machine that would run it lacks")
	ErrNoLevel   = errors.New("names a level act a machine that would run it cannot take")
	ErrNoTool    = errors.New("names a tool the roost does not have")
	ErrToolUse   = errors.New("uses a tool in a way its definition does not allow")
)

// EachScenario reads the roost's scenarios one at a time, in name order, giving each to f, which may keep it or let it
// go. Their files share the directory's limits, and their nodes the roost-wide budget. A roost with no scenarios
// directory has none; dotfiles are not read.
func (r *Roost) EachScenario(f func(name string, s *scenariofile.Scenario) error) error {
	return each(r, scenarios, maxScenarios, scenariofile.MaxBytes, maxScenarioTotal,
		nodeReader(maxRoostNodes), scenariofile.ReadWithin, f)
}

// Scenario is the scenario named name, read from its file. One the roost lacks is yamlfile.ErrMissing. The name must be
// one the directory lists, exactly, so that a filesystem that folds case reads no scenario EachScenario would not.
func (r *Roost) Scenario(name string) (*scenariofile.Scenario, error) {
	label := scenarios + "/" + name + ".yaml"
	switch ok, err := kind(r.root, scenarios, scenarios); {
	case err != nil:
		return nil, err
	case !ok:
		return nil, refused(label, yamlfile.ErrMissing)
	}
	d, err := r.root.OpenRoot(scenarios)
	if err != nil {
		return nil, refused(label, yamlfile.ErrMissing)
	}
	defer d.Close()
	names, err := yamlFiles(d.FS(), scenarios, maxScenarios)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(names, name+".yaml") {
		return nil, refused(scenarios, yamlfile.ErrMissing)
	}
	limits := yamlfile.Limits{Bytes: scenariofile.MaxBytes, Files: 1, Total: scenariofile.MaxBytes}
	data, err := yamlfile.New(limits).File(d.FS(), name+".yaml")
	if err != nil {
		return nil, refused(label, err)
	}
	s, err := scenariofile.ReadWithin(data, nil)
	if err != nil {
		return nil, refused(label, err)
	}
	return s, nil
}

// Offered are the needs the machine o offers a scenario: its features and the capabilities of its tree.
func (r *Roost) Offered(o *machinefile.Machine, table profile.Table) ([]string, error) {
	var caps []string
	if o.Platform != "" {
		var err error
		if caps, err = r.Capabilities(o.Platform); err != nil {
			return nil, err
		}
	}
	return machinefile.Offers(o, table, caps), nil
}

// StartOf is where scenario s starts machine, whose platform tree is tree, empty for none. The machine's own entry in the
// scenario decides, else the scenario's start, else the only bundle the tree has. A tree with several and no start is none:
// nothing is guessed, and ok is false. A machine with no tree starts on no bundle. The launch turns on the switches of the
// bundle's own capture of the machine.
func (r *Roost) StartOf(s *scenariofile.Scenario, machine, tree string) (l Launch, ok bool, err error) {
	at := s.Start
	if o, found := s.Machines[machine]; found && o.Start != nil {
		at = o.Start
	}
	l = Launch{Tree: tree, Machine: machine}
	if tree == "" {
		return l, true, nil
	}
	if at != nil {
		l.Bundle = at.Bundle
	} else {
		bundles, err := r.Bundles(tree)
		if err != nil || len(bundles) != 1 {
			return Launch{}, false, err
		}
		l.Bundle = bundles[0]
	}
	if l.On, err = r.CaptureOn(tree, l.Bundle, machine); err != nil {
		return Launch{}, false, err
	}
	return l, true, nil
}
