// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/yamlfile"
)

// ErrVariants is a roost whose machines, or whose sets' lists of captures, hold more variants than a check takes.
var ErrVariants = errors.New("hold more variants than a check takes")

// The refusals of a listed capture: a set of a tree that names a machine the tree does not have, or switches of it that
// it does not have, and a machine of a tree that no set of it names.
var (
	ErrReference    = errors.New("lists a capture of a machine or switch that does not hold")
	ErrUnreferenced = errors.New("is a machine of a platform tree that no set of the tree names")
	ErrUnreachable  = errors.New("holds a capture that no bundle of the tree can be in")
	ErrUnusedState  = errors.New("declares a state that no capture of the tree names")
)

// maxVariants bounds the starts that a check makes, and the captures that it lists, each by itself.
var maxVariants = 1 << 10

// Launch is one start of a machine: the platform tree it is modelled on at a bundle, and the switches of its capture turned
// on, or the sanitized capture of the roost it serves in place of a machine's.
type Launch struct {
	Tree, Bundle, Machine string
	On                    []string
	Sanitized             string
}

// Checked is what a check of a roost read: the starts of its machines, and the captures its sets list beside their primary.
type Checked struct {
	starts, entries []Launch
	acts            []*scenarioActs
	emulated        []emulation
	notices         []string
}

// Notices are what the check found that a roost may have and is probably a mistake, one line each, which names the file and
// what is wrong there. A true roost may have any of them, so none is a refusal.
func (c *Checked) Notices() []string { return c.notices }

// emulation is the emulation file of a controller of a platform tree, by its path in the roost.
type emulation struct {
	file, controller string
	*platform.Emulation
}

// emulations are the emulation files of the trees, each once.
func emulations(names []string, trees map[string]*loaded) (out []emulation) {
	for _, name := range names {
		files := trees[name].platforms[0].Emulation // the tree's, whatever the bundle
		for _, c := range slices.Sorted(maps.Keys(files)) {
			out = append(out, emulation{platforms + "/" + name + "/emulation/" + c + ".yaml", c, files[c]})
		}
	}
	return out
}

// EachRecipe gives f each recipe of each emulation file, with the file, the controller it is of and the recipe's place in the
// file. It stops at the first error f returns.
func (c *Checked) EachRecipe(f func(file, controller, at string, r *platform.Recipe) error) error {
	for _, e := range c.emulated {
		for i := range e.Recipes {
			if err := f(e.file, e.controller, "/recipes/"+strconv.Itoa(i), &e.Recipes[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// EachIPMI gives f each command over IPMI of each scenario's steps, once whichever machines run it, with the scenario's file
// and the command's place in it. It stops at the first error f returns.
func (c *Checked) EachIPMI(f func(file, at string, s *scenariofile.IPMI) error) error {
	for _, sc := range c.acts {
		if err := sc.s.EachIPMI(func(_ int, at string, s *scenariofile.IPMI) error { return f(sc.file, at, s) }); err != nil {
			return err
		}
	}
	return nil
}

// scenarioActs is a scenario, and each way the check runs it.
type scenarioActs struct {
	file string
	s    *scenariofile.Scenario
	runs []actRun
}

// actRun is a machine that runs a scenario, with the parameters it gives and the roles of its family; a scenario no
// machine runs has one run with its own parameters and none.
type actRun struct {
	machine string
	with    map[string]scenariofile.Param
	roles   map[string]string
}

// EachAct gives f each operator step of each scenario, once for each machine that runs it, or once with no machine for a
// scenario none runs, each entry of its schedule before them as the schedule-add that loads it; it stops at the first
// error f returns.
func (c *Checked) EachAct(f func(scenariofile.StepAct) error) error {
	for _, sc := range c.acts {
		for _, run := range sc.runs {
			if err := sc.s.EachAct(run.with, run.roles, func(a scenariofile.StepAct) error {
				a.File, a.Machine = sc.file, run.machine
				return f(a)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Starts are the starts of the check, none twice: for each platform tree, at each bundle, the primary capture of the
// bundle's exposing set, a roost machine on the switches the capture turns on or a sanitized capture of the roost; then,
// for each bundle that a scenario starts a machine of the tree on, that machine with no switch on, unless it is the
// primary's own. The other captures a set lists are Entries.
func (c *Checked) Starts() []Launch { return slices.Clone(c.starts) }

// Entries are the starts of the captures that sets list beside their primary, one each: each on the first bundle, in
// order, whose levels it shows and that takes its templates from the set that lists it.
func (c *Checked) Entries() []Launch { return slices.Clone(c.entries) }

// launches gives each platform tree its starts, at most maxVariants in all: at each bundle the primary capture of its
// exposing set, with the switches it turns on, then each bundle that a scenario starts a machine of the tree on, once.
func launches(trees []string, loads map[string]*loaded, ms []*seen, entries []Launch) (*Checked, error) {
	ch := &Checked{entries: entries}
	add := func(l Launch) error {
		if !slices.ContainsFunc(ch.starts, func(have Launch) bool { return same(have, l) }) {
			if ch.starts = append(ch.starts, l); len(ch.starts) > maxVariants {
				return refused(machines, ErrVariants)
			}
		}
		return nil
	}
	for _, tree := range trees {
		l := loads[tree]
		for i, b := range l.bundles {
			_, set := l.platforms[i].Exposing()
			if set == nil {
				return nil, refused(platforms+"/"+tree, ErrReference)
			}
			ref := set.Primary()
			if err := add(Launch{Tree: tree, Bundle: b, Machine: ref.Machine, On: bundleOn(l.platforms[i], ref.Machine),
				Sanitized: ref.Sanitized}); err != nil {
				return nil, err
			}
		}
	}
	for _, m := range ms {
		if m.platform == "" {
			continue
		}
		for _, b := range m.starts {
			if err := add(Launch{Tree: m.platform, Bundle: b, Machine: m.name}); err != nil {
				return nil, err
			}
		}
	}
	return ch, nil
}

// CaptureOn are the switches turned on for the capture of machine at the bundle of the tree: those of the primary capture
// the bundle's exposing set lists, when it is for that machine, else none.
func (r *Roost) CaptureOn(tree, bundle, machine string) ([]string, error) {
	p, err := r.Platform(tree, bundle)
	if err != nil {
		return nil, err
	}
	return bundleOn(p, machine), nil
}

// bundleOn are the switches the primary capture of the platform's exposing set turns on, when it is for machine, else none.
func bundleOn(p *platform.Platform, machine string) []string {
	if _, set := p.Exposing(); set != nil && set.Primary().Machine == machine {
		return slices.Clone(set.Primary().On)
	}
	return nil
}

// same says whether two starts are one: the tree, the machine or the sanitized capture, and the bundle, whose capture
// fixes the switches.
func same(a, b Launch) bool {
	return a.Tree == b.Tree && a.Machine == b.Machine && a.Sanitized == b.Sanitized && a.Bundle == b.Bundle
}

// checkCaptures holds every capture the sets a tree selects list to the roost, and returns the starts of those beside each
// set's primary. Each machine named is one of the tree, with the switches turned on; every machine of the tree is named by
// some capture; every state the tree declares is named by one; and each capture shows levels some bundle that takes its
// templates from the set that lists it is at, the primary included.
func checkCaptures(trees []string, loads map[string]*loaded, ms []*seen) ([]Launch, error) {
	var entries []Launch
	for _, tree := range trees {
		l := loads[tree]
		named, states := map[string]bool{}, map[string]bool{}
		holders := map[string][]platform.Capture{}
		var order []string
		for _, p := range l.platforms {
			if _, set := p.Exposing(); set == nil {
				return nil, refused(platforms+"/"+tree, ErrReference)
			}
			for _, s := range p.Sets {
				if _, seen := holders[s.CaptureSet]; !seen {
					holders[s.CaptureSet] = s.Captures
					order = append(order, s.CaptureSet)
				}
			}
		}
		for _, h := range order {
			for n, c := range holders[h] {
				if c.Sanitized == "" {
					at := fmt.Sprintf("controllers/%s.yaml: /captures/%d", h, n)
					i := slices.IndexFunc(ms, func(m *seen) bool { return m.name == c.Machine })
					if i < 0 || ms[i].platform != tree {
						return nil, refused(platforms+"/"+tree, placed(ErrReference, "%s/machine", at))
					}
					sw := slices.IndexFunc(c.On, func(sw string) bool { return !slices.Contains(ms[i].switches, sw) })
					if sw >= 0 {
						return nil, refused(platforms+"/"+tree, placed(ErrReference, "%s/on/%d", at, sw))
					}
					named[c.Machine] = true
				}
				for _, st := range c.States {
					states[st] = true
				}
			}
		}
		for _, m := range ms {
			if m.platform == tree && !named[m.name] {
				return nil, refused(machines+"/"+m.name+".yaml", ErrUnreferenced)
			}
		}
		for _, st := range slices.Sorted(maps.Keys(l.platforms[0].States.Entries)) {
			if !states[st] {
				return nil, refused(platforms+"/"+tree+"/states.yaml", placed(ErrUnusedState, "/entries/%s", st))
			}
		}
		for _, h := range order {
			if !slices.ContainsFunc(l.platforms, func(p *platform.Platform) bool { return exposesFrom(p, h) }) {
				continue
			}
			for i, c := range holders[h] {
				at := starting(l.platforms, h, c)
				switch {
				case at < 0:
					return nil, refused(platforms+"/"+tree, placed(ErrUnreachable, "controllers/%s.yaml: /captures/%d", h, i))
				case i > 0:
					entries = append(entries, Launch{Tree: tree, Bundle: l.bundles[at], Machine: c.Machine,
						On: slices.Clone(c.On), Sanitized: c.Sanitized})
				}
			}
		}
	}
	if len(entries) > maxVariants {
		return nil, refused(platforms, fmt.Errorf("%w: over %d captures that sets list beside their primary", ErrVariants,
			maxVariants))
	}
	return entries, nil
}

// exposesFrom says whether the controller p exposes takes its templates from the set holder.
func exposesFrom(p *platform.Platform, holder string) bool {
	_, set := p.Exposing()
	return set.CaptureSet == holder
}

// Starting is the bundle of the tree held in fsys that a check starts c on, listed in the set holder, a controller/level
// id: the first by name that takes it; "" where none does.
func Starting(fsys fs.FS, holder string, c platform.Capture) (string, error) {
	es, err := fs.ReadDir(fsys, "bundles")
	if err != nil {
		return "", refused("bundles", yamlfile.ErrRead)
	}
	var names []string
	for _, e := range es {
		if name, ok := strings.CutSuffix(e.Name(), ".yaml"); ok && !strings.HasPrefix(name, ".") && !e.IsDir() {
			names = append(names, name)
		}
	}
	if len(names) == 0 || len(names) > maxBundles {
		return "", tooMany("bundles", maxBundles)
	}
	slices.Sort(names)
	pls, err := platform.LoadBundles(fsys, names)
	if err != nil {
		return "", err
	}
	if at := starting(pls, holder, c); at >= 0 {
		return names[at], nil
	}
	return "", nil
}

// starting is the index of the first of pls that takes c, listed in the set holder; -1 where none does.
func starting(pls []*platform.Platform, holder string, c platform.Capture) int {
	return slices.IndexFunc(pls, func(p *platform.Platform) bool { return takes(p, holder, c) })
}

// takes says whether p is at the levels c shows, with its exposing set taking its templates from the set holder.
func takes(p *platform.Platform, holder string, c platform.Capture) bool {
	_, set := p.Exposing()
	return set.CaptureSet == holder && c.StartsAt(&p.Bundle)
}
