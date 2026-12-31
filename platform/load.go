// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// Load reads the platform tree at the root of fsys for sel, and refuses it unless every file it reads is known
// and valid and every selected set has its templates. fsys must keep every path within the tree, as an
// os.Root's FS does: a file is checked to be regular before it is opened and again once open, and a FIFO swapped
// in between the two blocks the open.
func Load(fsys fs.FS, sel Selection) (*Platform, error) {
	l := &loader{r: reader{fsys: fsys}, sets: map[string]*setFile{}}
	p, err := l.load(sel)
	if err != nil {
		return nil, l.r.lined(err)
	}
	return p, nil
}

// LoadBundles loads the tree at the root of fsys for each of bundles, with no variant, as Load would, and returns what it
// loaded, one platform for each bundle in order. It reads the sets that no bundle selects too, each on its own. It reads
// and decodes each file once: the bundles share one reader's
// limits, so the whole check costs what one tree read does, and the platforms share what they hold in common.
func LoadBundles(fsys fs.FS, bundles []string) ([]*Platform, error) {
	l := &loader{r: reader{fsys: fsys}, sets: map[string]*setFile{}}
	out := make([]*Platform, 0, len(bundles))
	for _, b := range bundles {
		p, err := l.load(Selection{Bundle: b})
		if err != nil {
			return nil, l.r.lined(err)
		}
		out = append(out, p)
	}
	if len(out) > 0 {
		if err := cmp.Or(checkStepsBundles(out[0].Steps, bundles), checkStepsRead(out)); err != nil {
			return nil, l.r.lined(err)
		}
	}
	unselected, err := l.unselected()
	if err != nil {
		return nil, l.r.lined(err)
	}
	if len(out) > 0 {
		var sets []*ControllerSet
		for _, s := range l.sets {
			sets = append(sets, &s.ControllerSet)
		}
		if err := out[0].Hardware.checkAlarmsOf(sets); err != nil {
			return nil, l.r.lined(err)
		}
	}
	all := make(map[string]Bundle, len(out))
	ipmi := map[string]map[string]*Set{}
	for i, p := range out {
		all[bundles[i]] = p.Bundle
		for c, sets := range p.ipmi {
			if ipmi[c] == nil {
				ipmi[c] = map[string]*Set{}
			}
			maps.Copy(ipmi[c], sets)
		}
	}
	for _, p := range out {
		p.Bundles, p.ipmi, p.Unselected = all, ipmi, unselected
	}
	return out, nil
}

type loader struct {
	r    reader
	p    *Platform
	sets map[string]*setFile // every set read, by id
	// whole, when not nil, is the tree's own files, read once for every bundle LoadBundles loads.
	whole *Platform
	// pci is every PCI layout of the tree.
	pci []pciLayout
}

type setFile struct {
	id, controller, level string
	ControllerSet
	own        bool // it lists captures
	used       bool // a bundle selects it, or a set that one selects takes its templates from it
	templates  string
	resolved   bool
	resolveErr error
}

func (s *setFile) sources() int {
	n := 0
	for _, has := range []bool{s.own, s.CapturedIn != "", s.TemplatesFrom != ""} {
		if has {
			n++
		}
	}
	return n
}

func (l *loader) load(sel Selection) (*Platform, error) {
	if !naming.Valid(sel.Bundle) {
		return nil, fmt.Errorf("platform: the selection %w: a bundle that is not an id", ErrMalformed)
	}
	l.p = &Platform{Sets: map[string]*Set{}}
	p := l.p
	if l.whole != nil {
		p.Topology, p.Hardware, p.Divergences, p.States, p.Images, p.Placement = l.whole.Topology, l.whole.Hardware,
			l.whole.Divergences, l.whole.States, l.whole.Images, l.whole.Placement
		p.Steps, p.Emulation, p.Layout, p.Physics = l.whole.Steps, l.whole.Emulation, l.whole.Layout, l.whole.Physics
	} else {
		if err := l.r.decode("topology.yaml", "Topology", &p.Topology, false); err != nil {
			return nil, err
		}
		if err := checkTopology(&p.Topology); err != nil {
			return nil, err
		}
		if err := l.r.stray(p.Topology.Controllers); err != nil {
			return nil, err
		}
		if err := l.steps(); err != nil {
			return nil, err
		}
	}
	if p.Steps != nil {
		if _, ok := p.Steps.Next[sel.Bundle]; !ok {
			return nil, refusal(stepsFile, ErrReference, "/next: no list for bundle "+sel.Bundle)
		}
	}
	name := "bundles/" + sel.Bundle + ".yaml"
	if err := l.r.decode(name, "Bundle", &p.Bundle, false); err != nil {
		return nil, err
	}
	if err := checkBundle(name, &p.Bundle, &p.Topology); err != nil {
		return nil, err
	}
	if l.whole == nil {
		if err := l.r.decode("hardware.yaml", "Hardware", &p.Hardware, false); err != nil {
			return nil, err
		}
		if err := p.Hardware.checkControllers(&p.Topology); err != nil {
			return nil, err
		}
		if _, err := p.Hardware.Rules(); err != nil {
			return nil, err
		}
	}
	if err := cmp.Or(p.checkReadiness(), p.Hardware.checkVersions(name, &p.Bundle)); err != nil {
		return nil, err
	}
	if l.whole == nil {
		if err := l.emulations(); err != nil {
			return nil, err
		}
		var err error
		if l.pci, err = l.r.pciLayouts(&p.Hardware, nil); err != nil {
			return nil, err
		}
		if err := l.r.decode("divergences.yaml", "Divergences", &p.Divergences, true); err != nil {
			return nil, err
		}
		if err := checkDivergences(&p.Divergences); err != nil {
			return nil, err
		}
		if err := l.r.decode("states.yaml", "States", &p.States, true); err != nil {
			return nil, err
		}
		if err := checkStates(&p.States); err != nil {
			return nil, err
		}
		if err := l.r.decode("images.yaml", "Images", &p.Images, true); err != nil {
			return nil, err
		}
		if err := checkImages(&p.Images, &p.Hardware); err != nil {
			return nil, err
		}
		if err := l.r.decode(placementFile, "Placement", &p.Placement, true); err != nil {
			return nil, err
		}
		if err := checkPlacement(&p.Placement); err != nil {
			return nil, err
		}
		if err := l.layout(); err != nil {
			return nil, err
		}
		if p.Physics, err = p.Hardware.device(p.Layout); err != nil {
			return nil, err
		}
		l.whole = p
	}
	p.PCI = pciAt(l.pci, p.Bundle.Components)
	controllers := slices.Sorted(maps.Keys(p.Topology.Controllers))
	selected := map[string]*setFile{}
	for _, c := range controllers {
		s, err := l.set(c + "/" + p.Bundle.Controllers[c])
		if err != nil {
			return nil, err
		}
		s.used, selected[c] = true, s
	}
	for _, c := range controllers {
		if err := l.selectSet(selected[c], selected); err != nil {
			return nil, err
		}
	}
	p.ipmi = map[string]map[string]*Set{}
	for c, s := range p.Sets {
		if s.IPMI != nil {
			p.ipmi[c] = map[string]*Set{sel.Bundle: s}
		}
	}
	if p.Steps != nil {
		if err := checkStepsRefusal(p.Steps, p.Sets); err != nil {
			return nil, err
		}
	}
	if err := l.emulatedFRUs(); err != nil {
		return nil, err
	}
	l.cover(selected)
	return p, nil
}

// steps reads the firmware step graph where the tree has one.
func (l *loader) steps() error {
	var s Steps
	if err := l.r.decode(stepsFile, "FirmwareSteps", &s, true); err != nil {
		return err
	}
	if s.Kind == "" {
		return nil
	}
	if err := checkSteps(&s); err != nil {
		return err
	}
	l.p.Steps = &s
	return nil
}

// emulations reads the emulation file of each controller that has one.
func (l *loader) emulations() error {
	for _, c := range slices.Sorted(maps.Keys(l.p.Topology.Controllers)) {
		name := "emulation/" + c + ".yaml"
		var e Emulation
		if err := l.r.decode(name, "Emulation", &e, true); err != nil {
			return err
		}
		if e.Kind == "" {
			continue
		}
		if err := checkEmulation(name, c, &e, &l.p.Topology, &l.p.Hardware); err != nil {
			return err
		}
		if l.p.Emulation == nil {
			l.p.Emulation = map[string]*Emulation{}
		}
		l.p.Emulation[c] = &e
	}
	return nil
}

// emulatedFRUs holds each EEPROM of the recipe that runs the controller at the selected bundle to the FRU devices that the
// controller's set of every level the recipe holds for serves over IPMI, as the controller goes on with that recipe at any
// level the node moves to. A level that has no set file is one that no bundle selects.
func (l *loader) emulatedFRUs() error {
	for _, c := range slices.Sorted(maps.Keys(l.p.Emulation)) {
		e := l.p.Emulation[c]
		i := e.at(l.p.Bundle.Controllers[c])
		if i < 0 {
			continue
		}
		for _, level := range l.p.Topology.Controllers[c].Levels {
			if e.at(level) != i {
				continue
			}
			s, err := l.set(c + "/" + level)
			if errors.Is(err, ErrMissing) {
				continue
			}
			if err != nil {
				return err
			}
			for j, x := range e.Recipes[i].I2C {
				if x.Kind == PartEEPROM && !s.IPMI.ServesFRU(*x.FRU) {
					return refusal("emulation/"+c+".yaml", ErrReference, fmt.Sprintf("/recipes/%d/i2c/%d/fru: %s %s", i, j,
						"a FRU device the controller does not serve at level", level))
				}
			}
		}
	}
	return nil
}

// unselected reads the set files that no load of a bundle came to, and names every set that none uses, sorted.
func (l *loader) unselected() ([]string, error) {
	files, err := fs.Glob(l.r.fsys, setPath("*/*"))
	if err != nil {
		return nil, fmt.Errorf("platform: controllers %w", ErrRead)
	}
	var out []string
	for _, f := range files {
		sid := strings.TrimSuffix(strings.TrimPrefix(f, "controllers/"), ".yaml")
		if _, _, ok := parseSet(sid); !ok {
			continue // a dotfile; anything else that is outside the layout is refused as stray
		}
		s, err := l.set(sid)
		if err != nil {
			return nil, err
		}
		if !s.used {
			out = append(out, sid)
		}
	}
	return out, nil
}

// parseSet splits a set id into its controller and level, each a valid name.
func parseSet(sid string) (controller, level string, ok bool) {
	controller, level, ok = strings.Cut(sid, "/")
	return controller, level, ok && naming.Valid(controller) && naming.Valid(level)
}

func (l *loader) set(sid string) (*setFile, error) {
	if s, ok := l.sets[sid]; ok {
		return s, nil
	}
	controller, level, _ := parseSet(sid) // every id was checked before it was joined into one
	file := setPath(sid)
	s := &setFile{id: sid, controller: controller, level: level}
	if err := l.r.decode(file, "ControllerSet", &s.ControllerSet, false); err != nil {
		return nil, err
	}
	if k := s.Key; k != nil && k.Image.Version == "" {
		return nil, refusal(file, ErrMalformed, "/key/image/version: a key with no version")
	}
	if s.Key != nil && l.joined(controller) {
		return nil, refusal(file, ErrMalformed, "/key: a key on a set seen only through a join, which nothing reads")
	}
	if s.Capabilities.SurfaceLife != nil && l.joined(controller) {
		return nil, refusal(file, ErrMalformed,
			"/capabilities/surface-life: a surface life on a set seen only through a join, which has no surface")
	}
	if s.IPMI != nil && l.joined(controller) {
		return nil, refusal(file, ErrMalformed, "/ipmi: a set seen only through a join, which has no address to serve it at")
	}
	if sl := s.Capabilities.SurfaceLife; sl != nil && sl.IPMI != nil && s.IPMI == nil {
		return nil, refusal(file, ErrMalformed,
			"/capabilities/surface-life/ipmi: a life of the ipmi surface on a set that states no ipmi")
	}
	if err := l.p.Hardware.checkSet(file, &s.ControllerSet); err != nil {
		return nil, err
	}
	if err := l.p.Hardware.checkAlarmsIn(file, &s.ControllerSet); err != nil {
		return nil, err
	}
	if i := s.IPMI; i != nil && i.Firmware != nil && !firmwareOf(&l.p.Hardware, *i.Firmware) {
		return nil, refusal(file, ErrReference, "/ipmi/firmware: no firmware of a component")
	}
	if err := l.p.Hardware.checkParts(s.IPMI); err != nil {
		return nil, refusal(file, ErrReference, err.Error())
	}
	if i := s.IPMI; i != nil && i.SOL != nil && !i.SOL.on(&l.p.Hardware, l.p.Hardware.Wiring[controller].Power) {
		return nil, refusal(file, ErrReference, "/ipmi/sol/computer: no computer of the hardware")
	}
	if ld := s.Capabilities.Ladder; ld != nil && !ld.fits(l.joined(controller)) {
		return nil, refusal(file, ErrMalformed,
			"/capabilities/load: a load ladder counting connections a relayed controller never holds, "+
				"or requests past a silent step that reads none")
	}
	if d := s.Capabilities.Desync; d != nil && l.p.Hardware.Wiring[controller].Power == "" &&
		slices.ContainsFunc(d.Effects, func(e DesyncEffect) bool { return slices.Contains(hostEvents, e.Until) }) {
		return nil, refusal(file, ErrMalformed,
			"/capabilities/desync: a desync rule that waits for an event of a computer the controller does not power")
	}
	if a := s.Capabilities.Attestation; a != nil && slices.ContainsFunc(a.Parts, func(p AttestedPart) bool {
		_, ok := l.p.Hardware.Components[p.Part]
		return !ok
	}) {
		return nil, refusal(file, ErrReference, "/capabilities/attestation: an attested part the hardware does not hold")
	}
	if m := s.Capabilities.MachineActs; m != nil && slices.ContainsFunc(m.Acts, func(a MachineAct) bool {
		return a.Computer != "" && a.Computer != l.p.Hardware.Wiring[controller].Power
	}) {
		return nil, refusal(file, ErrReference,
			"/capabilities/machine-acts: a machine act on a computer the controller does not power")
	}
	if err := l.p.Hardware.checkSkips(controller, &s.ControllerSet); err != nil {
		return nil, refusedBy(file, err)
	}
	if err := l.p.Hardware.checkChoices(controller, s.Capabilities.Choices); err != nil {
		return nil, refusedBy(file, err)
	}
	if err := l.p.Hardware.checkCertificates(controller, &s.Capabilities); err != nil {
		return nil, refusedBy(file, err)
	}
	if u := s.Capabilities.FirmwareUpdate; u != nil {
		for _, im := range l.p.Images.Entries {
			if _, stated := u.Refusals[im.Refuse]; im.Refuse != "" && !stated {
				return nil, refusal(file, ErrReference,
					"/capabilities/firmware-update/refusals: an image refused by a refusal the set does not state")
			}
		}
		if err := cmp.Or(l.p.Hardware.checkRequires(u), l.p.Hardware.checkTargets(controller, u)); err != nil {
			return nil, refusedBy(file, fault.Below(err, "/capabilities/firmware-update"))
		}
		if u.Phases != nil {
			if err := l.p.Hardware.checkResets(controller, u.Phases.Activate); err != nil {
				return nil, refusedBy(file, fault.Below(err, "/capabilities/firmware-update/phases/activate"))
			}
		}
	}
	for i := range s.Stated {
		s.Stated[i].Stated = true
		if while := s.Stated[i].While; while != "" {
			s.Stated[i].Guard, _ = l.p.Hardware.Guard(while) // which checkSet has held to its form
		}
	}
	if s.Captures != nil && len(s.Captures) == 0 {
		return nil, refusal(file, ErrMalformed, "/captures: a list of captures with none")
	}
	s.own = len(s.Captures) > 0
	if s.sources() > 1 {
		return nil, refusal(file, ErrTwoSources, "it has one of captures, capturedIn and templatesFrom")
	}
	l.sets[sid] = s
	if !s.own {
		return s, nil
	}
	if l.joined(controller) {
		return nil, refusal(file, ErrMalformed, "/captures: a capture belongs to the exposing controller's set")
	}
	if err := l.checkCaptures(s); err != nil {
		return nil, err
	}
	return s, nil
}

// selectSet resolves a selected set and records where its templates come from. A joined set takes its records from
// the active combination's capture when that capture saw it at its level.
func (l *loader) selectSet(s *setFile, selected map[string]*setFile) error {
	templates, err := l.resolve(s)
	if err != nil {
		return err
	}
	if l.joined(s.controller) {
		for _, c := range slices.Sorted(maps.Keys(selected)) {
			e := selected[c]
			if e.own && l.p.joinedBy(c, s.controller) && e.Captures[0].Levels[s.controller] == s.level {
				templates = e.id
				break
			}
		}
	}
	holder := l.sets[templates]
	l.p.Sets[s.controller] = &Set{ID: s.id, ControllerSet: s.ControllerSet, CaptureSet: templates, Captures: holder.Captures,
		ReferenceKey: holder.Key}
	return nil
}
