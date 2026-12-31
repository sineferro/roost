// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/start/quantity"
)

// treeNotices are what of the trees is allowed and is probably a mistake: a set that no bundle uses, a set
// whose image the family has no row for, where it has any, and what a platform says of its own sets.
func treeNotices(table profile.Table, names []string, trees map[string]*loaded) (notices []string) {
	rows := map[string]bool{}
	for k := range table.Images {
		rows[k.Family] = true
	}
	for _, name := range names {
		at := platforms + "/" + name + "/"
		tell := func(says string) {
			if !slices.Contains(notices, at+says) {
				notices = append(notices, at+says)
			}
		}
		for _, p := range trees[name].platforms {
			for _, d := range p.Doubts(table) {
				tell(d)
			}
			for _, d := range slices.Concat(misfilled(p), modeless(p), annotated(p)) {
				tell(d)
			}
			c, set := p.Exposing()
			family := p.Topology.Controllers[c].Family
			if set == nil || set.Key == nil || !rows[family] {
				continue
			}
			k := set.Key.Image
			key := profile.Key{Family: family, Line: k.Line, Channel: k.Channel, Version: k.Version}
			if _, held := table.Select(key); !held {
				tell("controllers/" + set.ID + ".yaml: /key/image: the family " + family + " has no row for it")
			}
		}
		p := trees[name].platforms[0]
		for _, sid := range p.Unselected {
			controller, level, _ := strings.Cut(sid, "/")
			why := "is selected by no bundle, so no node is ever at it"
			if !slices.Contains(p.Topology.Controllers[controller].Levels, level) {
				why = "is of a level that the topology does not list, so no node is ever at it"
			}
			tell("controllers/" + sid + ".yaml " + why)
		}
	}
	return notices
}

// noMessage is said of an id that no error can be made of.
const noMessage = ": no message of the Base registry, so no error is made of it"

// familyNotices are the rules for the answers a BMC makes itself that take none, the ids in the families' answers that are no
// message's, and the skews of relays that no Date can show. One that an image takes from its family's defaults is told there.
func familyNotices(table profile.Table) (notices []string) {
	for _, family := range slices.Sorted(maps.Keys(table.Rules)) {
		// Such an answer has no ETag, so another mark must tell that it is the BMC's.
		f := table.Rules[family].Fingerprint
		if bmc := f.Controllers[string(answerer.BMC)]; f.Generated.PathContains != "" && !bmc.Bare && bmc.Charset == nil &&
			bmc.Pragma == nil {
			notices = append(notices, families+"/"+family+".yaml: /fingerprint/generated: takes no answer, as the controller "+
				"bmc has none of the marks bare, charset and pragma")
		}
	}
	said := map[string]string{}
	for _, p := range familyParts(table) {
		tell := func(at, held, why string) {
			if said[p.family+at] == held {
				return
			}
			if p.at == atDefaults {
				said[p.family+at] = held
			}
			notices = append(notices, families+"/"+p.family+".yaml: "+p.at+at+why)
		}
		p.Messages(func(at, id string) {
			if _, ok := dmtf.BaseMessage(id); !ok {
				tell(at, id, noMessage)
			}
		})
		for _, id := range slices.Sorted(maps.Keys(p.Relays)) {
			if d := p.Relays[id].Skew.V; d%time.Second != 0 {
				tell("/relays/"+id+"/skew/value", d.String(), ": is not whole seconds, which are all that a Date has")
			}
		}
	}
	return notices
}

var argument = regexp.MustCompile(`%[1-9][0-9]*`)

// argumentsOf is how many arguments m has places for.
func argumentsOf(m dmtf.Message) int {
	places := map[string]bool{}
	for _, at := range argument.FindAllString(m.Text, -1) {
		places[at] = true
	}
	return len(places)
}

// misfill says that a message is given so many arguments and has places for others.
func misfill(given, places int) string {
	return fmt.Sprintf(": are %d, where the message has places for %d", given, places)
}

// misfilled are the answers of p's sets that refuse an update by an id that is no message of the Base registry or that their
// form has no body for, or give the message more or fewer arguments than it has places.
func misfilled(p *platform.Platform) (doubts []string) {
	for _, c := range slices.Sorted(maps.Keys(p.Sets)) {
		set := p.Sets[c]
		u := set.Capabilities.FirmwareUpdate
		if u == nil {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(u.Refusals)) {
			now := u.Refusals[name].Now
			if now == nil || now.Message == "" {
				continue
			}
			at := fmt.Sprintf("controllers/%s.yaml: /capabilities/firmware-update/refusals/%s/now/", set.ID, name)
			m, known := dmtf.BaseMessage(now.Message)
			switch given, places := len(now.MessageArgs), argumentsOf(m); {
			case now.Form == profile.Empty:
				doubts = append(doubts, at+"messageId: of an answer with no body, which nothing writes")
			case !known:
				doubts = append(doubts, at+"messageId"+noMessage)
			case now.MessageArgs != nil && given != places:
				doubts = append(doubts, at+"messageArgs"+misfill(given, places))
			}
		}
	}
	return doubts
}

// modeless are the sets of p whose mirrored boot order has modes that nothing takes.
func modeless(p *platform.Platform) (doubts []string) {
	for _, c := range slices.Sorted(maps.Keys(p.Sets)) {
		if m := p.Sets[c].Capabilities.MirroredBootOrder; m != nil && len(m.Modes) > 0 && m.ModePointer == "" {
			doubts = append(doubts, "controllers/"+p.Sets[c].ID+
				".yaml: /capabilities/mirrored-boot-order/modes: are given with no modePointer, so no mode is taken")
		}
	}
	return doubts
}

// annotated are the places of p's placement that are an annotation, which says something of a value and is none.
func annotated(p *platform.Platform) (doubts []string) {
	for _, id := range slices.Sorted(maps.Keys(p.Placement.Entries)) {
		for i, at := range p.Placement.Entries[id].At {
			if _, pointer, _ := strings.Cut(at, "#"); strings.Contains(pointer, "@") {
				doubts = append(doubts, fmt.Sprintf("placement.yaml: /entries/%s/at/%d: is an annotation, which is no "+
					"place's value", id, i))
			}
		}
	}
	return doubts
}

// places finds, as the machines are read one after another, the resources that a collection of one lists and it does not
// have, and what a tree names and no machine of it has: resources, and the properties that its alarms set. A tree with a
// sanitized capture is left out, as a check does not read what that has.
type places struct {
	wanted  map[string]map[string]string  // by tree, the path that each place in its files names
	taken   map[string]bool               // the trees that a machine is of
	setting map[string]*platform.Hardware // by tree, the hardware, where its alarms set properties
	unshown map[string][]string           // by tree, those that no machine has so far
	notices []string
}

func newPlaces(names []string, trees map[string]*loaded) *places {
	w := &places{wanted: map[string]map[string]string{}, taken: map[string]bool{},
		setting: map[string]*platform.Hardware{}, unshown: map[string][]string{}}
	for _, name := range names {
		if slices.ContainsFunc(trees[name].platforms, func(p *platform.Platform) bool {
			return slices.ContainsFunc(slices.Collect(maps.Values(p.Sets)), func(s *platform.Set) bool {
				return slices.ContainsFunc(s.Captures, func(c platform.Capture) bool { return c.Sanitized != "" })
			})
		}) {
			continue
		}
		p, want := trees[name].platforms[0], map[string]string{}
		for id, d := range p.Divergences.Entries {
			if d.Path != "" {
				want["divergences.yaml: /entries/"+id+"/path"] = d.Path
			}
		}
		for id, e := range p.Placement.Entries {
			for i, at := range e.At {
				path, _, _ := strings.Cut(at, "#")
				want[fmt.Sprintf("placement.yaml: /entries/%s/at/%d", id, i)] = path
			}
		}
		w.wanted[name] = want
		if h := &p.Hardware; slices.ContainsFunc(slices.Collect(maps.Values(h.Alarms)), func(a platform.Alarm) bool {
			return len(a.Set) > 0
		}) {
			w.setting[name] = h
		}
	}
	return w
}

// of takes what the machine name has from what its tree wants, and tells of a collection's first member that it has not.
func (w *places) of(name string, m *machinefile.Machine) {
	has := map[string]bool{}
	for _, r := range m.Resources {
		has[r.Path] = true
	}
	for _, f := range m.Failures {
		has[f.Path] = true
	}
	tell := func(says string) { w.notices = append(w.notices, machines+"/"+name+".yaml: "+says) }
	message := func(at string, e *machinefile.ErrorObject) {
		if e == nil {
			return
		}
		m, ok := dmtf.BaseMessage(e.MessageID)
		// More than the places are no mistake: a controller may list them beside a message that shows none.
		switch given, places := len(e.Args), argumentsOf(m); {
		case !ok:
			tell(at + "/error/messageId" + noMessage)
		case given < places:
			tell(at + "/error/args" + misfill(given, places))
		}
	}
	for i, f := range m.Failures {
		message("/failures/"+strconv.Itoa(i), f.Error)
	}
	for _, x := range []struct {
		at string
		a  *machinefile.Answer
	}{{"/answers/top", m.Answers.Top}, {"/answers/unauthorized", m.Answers.Unauthorized}} {
		if x.a != nil {
			message(x.at, x.a.Error)
		}
	}
	for _, i := range m.IdleEdits() {
		tell(fmt.Sprintf("/hostOff/edits/%d/path: no resource of the machine that answers with JSON while the host is off", i))
	}
	for i, r := range m.Resources {
		if r.Version != "" && r.Build == "" {
			tell(fmt.Sprintf("/resources/%d/version: a version with no build, which nothing writes", i))
		}
		if r.Collection == nil {
			continue
		}
		if j := slices.IndexFunc(r.Collection.Members, func(p string) bool { return !has[p] }); j >= 0 {
			tell(fmt.Sprintf("/resources/%d/collection/members/%d: a member that the machine does not have", i, j))
		}
	}
	if h := w.setting[m.Platform]; h != nil && (!w.taken[m.Platform] || len(w.unshown[m.Platform]) > 0) {
		var rs []quantity.Resource
		for i := range m.Resources {
			if r := m.Resources[i].Res(); r.Text == "" {
				rs = append(rs, quantity.Resource{Path: r.Path, Body: machinefile.Encode(r.Object(), machinefile.AnswerStyle{})})
			}
		}
		unshown := quantity.Unshown(h, rs)
		if w.taken[m.Platform] {
			unshown = slices.DeleteFunc(unshown, func(p string) bool { return !slices.Contains(w.unshown[m.Platform], p) })
		}
		w.unshown[m.Platform] = unshown
	}
	w.taken[m.Platform] = true
	maps.DeleteFunc(w.wanted[m.Platform], func(_, path string) bool { return has[path] })
}

// end tells of what no machine had, of each tree that has one.
func (w *places) end(names []string) {
	for _, name := range names {
		if !w.taken[name] {
			continue
		}
		for _, where := range slices.Sorted(maps.Keys(w.wanted[name])) {
			w.notices = append(w.notices, platforms+"/"+name+"/"+where+": a resource that no machine of the tree has")
		}
		for _, at := range w.unshown[name] {
			w.notices = append(w.notices, platforms+"/"+name+"/hardware.yaml: "+at+quantity.Unseen)
		}
	}
}
