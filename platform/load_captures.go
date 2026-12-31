// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// Covered reports whether each exposing controller's primary capture was taken in the selected combination: it names every
// controller's level, the exposing controller's own included, as the bundle does.
func (p *Platform) Covered() bool { return p.covered }

// CaptureSets are the sets of the tree at the root of fsys whose files list captures, as controller/level ids, sorted:
// those that no bundle selects too, which a load may not read. Each such file is read as a load reads a set's, within the
// tree's limits, and only its captures are taken from it.
func CaptureSets(fsys fs.FS) ([]string, error) {
	files, err := fs.Glob(fsys, setPath("*/*"))
	if err != nil {
		return nil, fmt.Errorf("platform: controllers %w", ErrRead)
	}
	r := reader{fsys: fsys}
	var out []string
	for _, f := range files {
		sid := strings.TrimSuffix(strings.TrimPrefix(f, "controllers/"), ".yaml")
		var s ControllerSet
		if _, _, ok := parseSet(sid); !ok {
			continue // the layout holds no such file; a load refuses it
		}
		if err := r.decode(f, "ControllerSet", &s, false); err != nil {
			return nil, err
		}
		if len(s.Captures) > 0 {
			out = append(out, sid)
		}
	}
	return out, nil
}

// setPath is the file of the set sid.
func setPath(sid string) string { return "controllers/" + sid + ".yaml" }

// ref reads the set that from names at at, refusing a name that is not a set's.
func (l *loader) ref(from *setFile, at, sid string) (*setFile, error) {
	controller, level, ok := parseSet(sid)
	if !ok {
		return nil, refusal(setPath(from.id), ErrMalformed, at+": something that is not a set id")
	}
	c, known := l.p.Topology.Controllers[controller]
	if _, err := fs.Stat(l.r.fsys, setPath(sid)); !known || !slices.Contains(c.Levels, level) || err != nil {
		return nil, refusal(setPath(from.id), ErrReference, at+": no set of the tree")
	}
	s, err := l.set(sid)
	if err == nil {
		s.used = true
	}
	return s, err
}

func (l *loader) joined(controller string) bool {
	return len(l.p.Topology.Controllers[controller].Exposed) == 0
}

// joinedBy reports whether exposing joins to controller.
func (p *Platform) joinedBy(exposing, controller string) bool {
	return slices.ContainsFunc(p.Topology.Joins, func(j Join) bool { return j.From == exposing && j.To == controller })
}

// resolve finds the set whose capture supplies s's templates, from its one template source.
func (l *loader) resolve(s *setFile) (string, error) {
	if s.resolved {
		return s.templates, s.resolveErr
	}
	s.resolved = true
	s.templates, s.resolveErr = l.source(s)
	return s.templates, s.resolveErr
}

func (l *loader) source(s *setFile) (string, error) {
	switch {
	case s.own:
		return s.id, nil
	case s.CapturedIn != "":
		if !l.joined(s.controller) {
			return "", refusal(setPath(s.id), ErrReference, "/capturedIn: only a joined set is captured in another")
		}
		t, err := l.ref(s, "/capturedIn", s.CapturedIn)
		if err != nil {
			return "", err
		}
		if !l.p.joinedBy(t.controller, s.controller) {
			return "", refusal(setPath(s.id), ErrReference, "/capturedIn: a set of a controller that does not expose it")
		}
		if !t.own {
			return "", refusal(setPath(s.id), ErrChain, "/capturedIn")
		}
		// A controller that answered nothing in the capture may have no level recorded there.
		if lv, ok := t.Captures[0].Levels[s.controller]; ok && lv != s.level {
			return "", refusal(setPath(s.id), ErrKey, "/capturedIn: a capture that shows it at another level")
		}
		return t.id, nil
	case s.TemplatesFrom != "":
		t, err := l.ref(s, "/templatesFrom", s.TemplatesFrom)
		if err != nil {
			return "", err
		}
		if t.controller != s.controller {
			return "", refusal(setPath(s.id), ErrReference, "/templatesFrom: a stand-in is a set of the same controller")
		}
		if t.TemplatesFrom != "" || t.sources() == 0 {
			return "", refusal(setPath(s.id), ErrChain, "/templatesFrom")
		}
		templates, err := l.resolve(t)
		if err != nil {
			return "", err
		}
		return templates, nil
	}
	return "", refusal(setPath(s.id), ErrTemplates, "it has one of captures, capturedIn and templatesFrom")
}

func (l *loader) checkCaptures(s *setFile) error {
	return l.p.CheckCaptures(s.controller, s.id, s.Captures)
}

// CheckCaptures holds the captures the set id of controller lists to the platform's topology and states, as its loader
// does: at most maxCaptures, each of one capture, with levels of controllers the set's controller joins, each at a level
// the topology has, and no two the same capture or showing the same conditions.
func (p *Platform) CheckCaptures(controller, id string, cs []Capture) error {
	if len(cs) > maxCaptures {
		return refusal(setPath(id), ErrMalformed, "/captures: more captures than a set lists, 16")
	}
	for i, c := range cs {
		err := p.checkCapture(controller, c)
		for _, d := range cs[:i] {
			err = cmp.Or(err, refuse(sameCapture(c, d), "", "a capture listed twice"),
				refuse(SameConditions(c, d), "", "a capture that shows the same conditions as another"))
		}
		if err != nil {
			return refusedBy(setPath(id), fault.Under(err, "captures", i))
		}
	}
	return nil
}

func (p *Platform) checkCapture(controller string, c Capture) error {
	missing := func(ok bool, at, why string) error {
		if ok {
			return nil
		}
		return &fault.Error{Kind: ErrReference, At: at, Why: why}
	}
	of := "/machine"
	if c.Machine == "" {
		of = "/sanitized"
	}
	over := func(key string, n int) error { return refuse(n > maxRefEntries, key, "more than 64 entries") }
	paths := map[string]bool{}
	return cmp.Or(refuse((c.Machine == "") == (c.Sanitized == ""), "", "not one of machine and sanitized"),
		refuse(!naming.Valid(c.Machine+c.Sanitized), of, "a capture that is not named by an id"),
		refuse(len(c.On) > 0 && c.Sanitized != "", "/on", "switches of a sanitized capture"),
		over("/on", len(c.On)), over("/levels", len(c.Levels)), over("/defects", len(c.Defects)),
		word("/hostPower", c.HostPower, []HostPower{"", PowerOff}),
		refuse(c.HostPower != "" && c.Machine != "", "/hostPower", "given of a machine, whose power is what its file says"),
		refuse(c.Unit != "" && !capdir.ValidUnit(c.Unit), "/unit",
			"a unit that is not a lower-case label of at most 32 characters"),
		refuse(!capdir.ValidStates(c.States), "/states", "states that are not at most 8 distinct ids"),
		fault.Each("states", c.States, func(name string) error {
			_, ok := p.States.Entries[name]
			return missing(ok, "", "a state that states.yaml does not declare")
		}),
		fault.Each("defects", c.Defects, func(d Defect) error {
			twice := paths[d.Path]
			paths[d.Path] = true
			return cmp.Or(refuse(d.Path == "", "/path", "left out"), refuse(twice, "/path", repeated),
				word("/breaks", d.Breaks, []jsondoc.Fault{jsondoc.DuplicateName, jsondoc.InvalidText}))
		}),
		fault.Each("on", c.On, func(sw string) error { return refuse(!naming.Valid(sw), "", "a switch that is not an id") }),
		once("on", c.On),
		fault.Values("levels", c.Levels, func(k, level string) error {
			return cmp.Or(missing(p.joinedBy(controller, k), "", "a controller that this one does not join"),
				missing(slices.Contains(p.Topology.Controllers[k].Levels, level), "", "a level the topology does not list"))
		}))
}

// sameCapture says whether a and b name one capture: the same sanitized capture, or the same machine on the same switches.
func sameCapture(a, b Capture) bool {
	return a.Sanitized == b.Sanitized && a.Machine == b.Machine &&
		slices.Equal(slices.Sorted(slices.Values(a.On)), slices.Sorted(slices.Values(b.On)))
}

// SameConditions says whether a and b show the same conditions, which no two captures of a set may: levels, host power,
// states as a set, and unit. A machine and a sanitized capture never do: a machine made of a capture is listed beside it,
// for scenarios to start while compare holds the tree to the capture.
func SameConditions(a, b Capture) bool {
	return (a.Machine == "") == (b.Machine == "") && maps.Equal(a.Levels, b.Levels) && a.HostPower == b.HostPower &&
		a.Unit == b.Unit &&
		slices.Equal(slices.Sorted(slices.Values(a.States)), slices.Sorted(slices.Values(b.States)))
}

// cover records whether each exposing controller's primary capture was taken in the selected combination.
func (l *loader) cover(selected map[string]*setFile) {
	p := l.p
	p.covered = false
	for _, c := range slices.Sorted(maps.Keys(selected)) {
		if l.joined(c) {
			continue
		}
		s := selected[c]
		if !s.own || p.Sets[c].CaptureSet != s.id {
			p.covered = false
			return
		}
		levels := maps.Clone(s.Captures[0].Levels)
		if levels == nil {
			levels = map[string]string{}
		}
		levels[c] = s.level
		if !maps.Equal(levels, p.Bundle.Controllers) {
			p.covered = false
			return
		}
		p.covered = true
	}
}
