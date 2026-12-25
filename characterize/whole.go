// SPDX-License-Identifier: BSD-3-Clause

package characterize

import "github.com/sineferro/roost/characterize/importer"

const nextLink = "Members@odata.nextLink"

// Cut is a collection that came in pages and that the machine may hold short: its path, shown as a gap's pointer is, and the
// members that the machine holds of it.
type Cut struct {
	At      string
	Members int
	Counted bool // no page of it is missing, and yet it counts more members than they give
}

// membersDepth is how many levels of a collection's body a member stands below: the body and its list.
const membersDepth = 2

// whole is m, the body of the resource r of the store s, with the members of its later pages where it is a collection that came
// in pages, and with no link to them; cut, with no path, says that it is short. A member that cannot be read is left out, and
// the link stays then. Spend is as Paged has it.
func whole(s *importer.Store, r importer.Resource, m Map, spend func(int) error) (body Map, cut *Cut, err error) {
	if link, _ := memberOf(m, nextLink).(string); link == "" {
		return m, nil, nil
	}
	p, listed, err := s.Paged(r, spend)
	if err != nil || !listed {
		return m, nil, err
	}
	members, _ := memberOf(m, "Members").(List)
	lost := false
	for _, e := range p.Members[p.Own:] {
		if v, ok := valueIn(e, membersDepth); ok {
			members = append(members, v)
		} else {
			lost = true
		}
	}
	for _, x := range m {
		switch x.Key {
		case "Members":
			x.Val = members
		case nextLink:
			if p.Next == "" && !lost {
				continue
			}
		}
		body = append(body, x)
	}
	if p.Short || p.Over || lost {
		cut = &Cut{Members: len(members), Counted: p.Over && !lost}
	}
	return body, cut, nil
}
