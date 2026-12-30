// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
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
			for _, d := range misfilled(p) {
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

// familyNotices are the ids in the families' answers that are no message's. One that an image takes from its family's defaults
// is told there.
func familyNotices(table profile.Table) (notices []string) {
	said := map[string]string{}
	for _, p := range familyParts(table) {
		p.Messages(func(at, id string) {
			if _, ok := dmtf.BaseMessage(id); ok || said[p.family+at] == id {
				return
			}
			if p.at == atDefaults {
				said[p.family+at] = id
			}
			notices = append(notices, families+"/"+p.family+".yaml: "+p.at+at+noMessage)
		})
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

// misfilled are the answers of p's sets that refuse an update by an id that is no message of the Base registry, or give the
// message more or fewer arguments than it has places.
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
			case !known:
				doubts = append(doubts, at+"messageId"+noMessage)
			case now.MessageArgs != nil && given != places:
				doubts = append(doubts, at+"messageArgs"+misfill(given, places))
			}
		}
	}
	return doubts
}

// places finds, as the machines are read one after another, the resources that a collection of one lists and it does not
// have, and those that a tree names and no machine of it has. A tree with a sanitized capture is left out, as a check does
// not read what that has.
type places struct {
	wanted  map[string]map[string]string // by tree, the path that each place in its files names
	taken   map[string]bool              // the trees that a machine is of
	notices []string
}

func newPlaces(names []string, trees map[string]*loaded) *places {
	w := &places{wanted: map[string]map[string]string{}, taken: map[string]bool{}}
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
	}
}
