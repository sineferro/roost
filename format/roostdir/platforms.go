// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/yamlfile"
)

// treeRead is what reading a platform tree gave, which is given again, not read again, to whoever asks for it next.
type treeRead struct {
	l   *loaded
	err error
}

// checkKeys holds each set of an exposing controller that a tree selects or takes its templates from to carry a key
// exactly where the controller's family reads one: from the image's name, by an image rule. The bundles of a tree that serve
// IPMI are held to one form of its users.
func checkKeys(table profile.Table, trees []string, loads map[string]*loaded) error {
	for _, tree := range trees {
		if _, err := loads[tree].platforms[0].IPMIUsers(string(answerer.BMC), table); err != nil {
			return refused(platforms+"/"+tree, fmt.Errorf("%w: %w", ErrIPMIUsers, err))
		}
		for _, p := range loads[tree].platforms {
			c, set := p.Exposing()
			rules, known := table.Rules[p.Topology.Controllers[c].Family]
			if set == nil || !known {
				continue
			}
			reads := rules.Key.Image.Source != (profile.Source{})
			if (set.Key != nil) != reads {
				return refused(platforms+"/"+tree+"/controllers/"+set.ID+".yaml", ErrSetKey)
			}
			if (set.ReferenceKey != nil) != reads {
				return refused(platforms+"/"+tree+"/controllers/"+set.CaptureSet+".yaml", ErrSetKey)
			}
		}
	}
	return nil
}

// atDefaults is the place of a family's defaults in its file.
const atDefaults = "/defaults"

// familyPart is a part of a family's file that holds a profile: its place, and the profile, over the family's own.
type familyPart struct {
	family, at string
	profile.Profile
}

// familyParts are the defaults of each family, each followed by the images of the family as they stand in its file.
func familyParts(table profile.Table) (out []familyPart) {
	for _, fam := range slices.Sorted(maps.Keys(table.Defaults)) {
		out = append(out, familyPart{fam, atDefaults, table.Defaults[fam]})
		first := len(out)
		for k, p := range table.Images {
			if k.Family == fam {
				out = append(out, familyPart{fam, table.Places[k], p})
			}
		}
		slices.SortFunc(out[first:], func(a, b familyPart) int {
			return cmp.Or(cmp.Compare(len(a.at), len(b.at)), cmp.Compare(a.at, b.at))
		})
	}
	return out
}

// checkActs refuses an OEM command of a family over IPMI that does what no reset does.
func checkActs(table profile.Table) error {
	for _, p := range familyParts(table) {
		for i, c := range p.IPMI.OEM.V {
			if c.Act != "" && !slices.Contains(platform.ResetActs, platform.ResetAct(c.Act)) {
				return refused(families+"/"+p.family+".yaml", fmt.Errorf("%w: %s/ipmi/oem/value/%d/act: none of %s", ErrNoAct,
					p.at, i, strings.Trim(strings.Join(strings.Fields(fmt.Sprint(platform.ResetActs)), ", "), "[]")))
			}
		}
	}
	return nil
}

// loaded is a platform tree the check loaded: its bundles, the capabilities any of them switches on, and the platform of
// each bundle, in the order of bundles.
type loaded struct {
	bundles, caps []string
	platforms     []*platform.Platform
}

// Platform is the platform tree at bundle. A tree is read for all its bundles at once and once, however many starts
// name it, its bytes charged to the roost's budget as a check charges them.
func (r *Roost) Platform(tree, bundle string) (*platform.Platform, error) {
	l, err := r.tree(tree)
	if err != nil {
		return nil, err
	}
	i := slices.Index(l.bundles, bundle)
	if i < 0 {
		return nil, refused(platforms+"/"+tree+"/bundles", ErrNoSuchBundle)
	}
	return l.platforms[i], nil
}

// treeNames are the names of the roost's platform trees, sorted.
func (r *Roost) treeNames() ([]string, error) {
	switch ok, err := kind(r.root, platforms, platforms); {
	case err != nil:
		return nil, err
	case !ok:
		return nil, nil
	}
	return entries(r.root, platforms, platforms, maxPlatforms, true)
}

// CaptureSets are the sets of every platform tree whose files list captures, as tree/controller/level, by tree and then
// by set: those that no bundle selects too. Each tree is loaded first.
func (r *Roost) CaptureSets() ([]string, error) {
	names, err := r.treeNames()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		if _, err := r.tree(name); err != nil {
			return nil, err
		}
		sets, err := r.captureSets(name)
		if err != nil {
			return nil, err
		}
		for _, s := range sets {
			out = append(out, name+"/"+s)
		}
	}
	return out, nil
}

// captureSets are the sets of the tree name whose files list captures, its reads charged to the roost's.
func (r *Roost) captureSets(name string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := platforms + "/" + name
	tree, err := r.root.OpenRoot(dir)
	if err != nil {
		return nil, refused(dir, yamlfile.ErrRead)
	}
	defer tree.Close()
	sets, err := platform.CaptureSets(charged{tree.FS(), &r.read})
	switch {
	case r.read.left < 0:
		return nil, refused(platforms, ErrBytes)
	case err != nil:
		return nil, fmt.Errorf("roost: %s: %w", dir, err)
	}
	return sets, nil
}

// Owns are the sets of controller that hold a capture of their own, among those the bundles of the tree select.
func (r *Roost) Owns(tree, controller string) ([]string, error) {
	l, err := r.tree(tree)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range l.platforms {
		if s := p.Sets[controller]; s != nil && s.CaptureSet == s.ID && !slices.Contains(out, s.ID) {
			out = append(out, s.ID)
		}
	}
	slices.Sort(out)
	return out, nil
}

// tree is the platform tree name loaded for each of its bundles, its reads charged to the roost's, the first time it is
// asked for. A name that is no id is refused unread.
func (r *Roost) tree(name string) (*loaded, error) {
	if !naming.Valid(name) {
		return nil, refused(platforms, ErrNoTree)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.trees[name]; ok {
		return t.l, t.err
	}
	l, err := r.read1(name)
	if r.trees == nil {
		r.trees = map[string]treeRead{}
	}
	r.trees[name] = treeRead{l, err}
	return l, err
}

// read1 loads the tree platforms/name for each of its bundles, its reads charged to the roost's.
func (r *Roost) read1(name string) (*loaded, error) {
	dir := platforms + "/" + name
	tree, err := r.root.OpenRoot(dir)
	if err != nil {
		return nil, refused(dir, yamlfile.ErrRead)
	}
	defer tree.Close()
	switch ok, err := kind(tree, "bundles", dir+"/bundles"); {
	case err != nil:
		return nil, err
	case !ok:
		return nil, refused(dir+"/bundles", yamlfile.ErrMissing)
	}
	bundles, err := entries(tree, "bundles", dir+"/bundles", maxBundles, false)
	if err != nil {
		return nil, err
	}
	if len(bundles) == 0 {
		return nil, refused(dir+"/bundles", yamlfile.ErrMissing)
	}
	pls, err := platform.LoadBundles(charged{tree.FS(), &r.read}, bundles)
	switch {
	case r.read.left < 0:
		return nil, refused(platforms, ErrBytes)
	case err != nil:
		return nil, fmt.Errorf("roost: %s: %w", dir, err)
	}
	return &loaded{bundles: bundles, caps: derivedNeeds(pls), platforms: pls}, nil
}

// PlatformBytes is the most bytes a check reads of the roost's platform trees in all.
func PlatformBytes() int { return maxPlatformBytes }
