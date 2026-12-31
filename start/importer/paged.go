// SPDX-License-Identifier: BSD-3-Clause

package importer

import (
	"encoding/json"
	"strconv"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/redfish"
)

// Paged is a collection over all the pages that a store holds of it.
type Paged struct {
	Members []json.RawMessage // each once: a BMC may give more on a page than its link steps by
	Own     int               // how many of them, the first, its own answer lists
	Next    string            // its link to a next page that is a resource of its own, whose members are not among these
	Short   bool              // a page of it is missing, that a link leads to
	Over    bool              // no page is missing, and yet it counts more members than they give
}

// Paged reads the pages of the collection r after its own, and says whether r is one. Each page's bytes are given to spend
// before it is read, whose error ends the read.
func (s *Store) Paged(r Resource, spend func(bytes int) error) (Paged, bool, error) {
	first, ok := listingOf(r.Body)
	if !ok {
		return Paged{}, false, nil
	}
	out := Paged{Members: first.members, Own: len(first.members)}
	have, read := map[string]bool{}, map[string]bool{"": true} // its own answer is the page of no query
	for _, e := range first.members {
		have[idOf(e)] = true
	}
	for link := first.next; link != ""; {
		path, query, asked := Split(redfish.ParseRef(redfish.Local(link)).Key)
		own := redfish.SamePath(path, r.Path) || redfish.SamePath(path, first.id)
		if _, held := s.Resource(path); held && !asked && !own {
			out.Next = link
			return out, true, nil
		}
		if own && read[query] {
			out.Short = first.count < 0 // a link back ends the pages, and only a count tells whether these are all
			break
		}
		page, held := s.Query(path, query)
		if !held {
			page, held = s.Query(path+"/", query)
		}
		if !held || !own || page.Status/100 != 2 {
			out.Short = true
			break
		}
		read[query] = true
		if err := spend(len(page.Body)); err != nil {
			return Paged{}, false, err
		}
		more, ok := listingOf(page.Body)
		if !ok {
			out.Short = true
			break
		}
		for _, e := range more.members {
			if id := idOf(e); id == "" || !have[id] {
				out.Members, have[id] = append(out.Members, e), true
			}
		}
		link = more.next
	}
	out.Over = !out.Short && first.count > len(out.Members)
	return out, true, nil
}

// CutBeside are the paths of the collections that the machine holds short of members, where the capture it was made of holds
// more. A machine that lists fewer and counts no more has fewer.
func CutBeside(machine, capture *Store) []string {
	free := func(int) error { return nil }
	var out []string
	for r := range machine.Lent() {
		if m, _, _ := machine.Paged(r, free); m.Short || m.Over {
			if c, ok := capture.Resource(r.Path); ok {
				if all, _, _ := capture.Paged(c, free); len(all.Members) > len(m.Members) {
					out = append(out, r.Path)
				}
			}
		}
	}
	return out
}

// listing is what a page of a collection says: how the collection names itself, its members, how many it counts, below 0
// where it does not say, and its link to the next page.
type listing struct {
	id, next string
	count    int
	members  []json.RawMessage
}

func listingOf(body []byte) (listing, bool) {
	var b struct {
		ID      json.RawMessage `json:"@odata.id"`
		Members json.RawMessage
		Count   json.RawMessage `json:"Members@odata.count"`
		Next    json.RawMessage `json:"Members@odata.nextLink"`
	}
	out := listing{}
	if jsondoc.Decode(body, &b) != nil || json.Unmarshal(b.Members, &out.members) != nil || out.members == nil {
		return listing{}, false
	}
	out.id, out.next = text(b.ID), text(b.Next)
	var err error
	if out.count, err = strconv.Atoi(string(b.Count)); err != nil {
		out.count = -1
	}
	return out, true
}

// text is raw as a string, empty where it is none.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// idOf is what a member of a collection names itself by, empty where it does not.
func idOf(member json.RawMessage) string {
	var m struct {
		ID json.RawMessage `json:"@odata.id"`
	}
	if json.Unmarshal(member, &m) != nil {
		return ""
	}
	return text(m.ID)
}
