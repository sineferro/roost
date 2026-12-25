// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"encoding/json/jsontext"
	"errors"
	"strings"

	"github.com/sineferro/roost/redfish"
)

// errRoot is a service root that a tolerant reader takes for JSON and the strict one refuses: a name given twice
// anywhere in it, or a byte that is not UTF-8. It may name another session collection to the BMC than to the run,
// so the run ends rather than take the standard one.
var errRoot = errors.New("the service root is not strictly JSON")

// rootLinks are the session collection and the Systems collection the service root names, each the standard
// one when it names none, or when root is no JSON at all, which names nothing. A Systems link the run would not
// read counts as none. A root that is JSON only to a tolerant reader is errRoot.
func rootLinks(root []byte) (collection, systems string, err error) {
	if redfish.Refused(root) {
		return "", "", errRoot
	}
	doc := readStrict[struct {
		Systems struct {
			ID string `json:"@odata.id"`
		}
		Links struct {
			Sessions struct {
				ID string `json:"@odata.id"`
			}
		}
	}](root)
	collection, systems = defaultCollection, defaultSystems
	if id := doc.Links.Sessions.ID; id != "" {
		collection = id
	}
	if id := doc.Systems.ID; readable(id) {
		systems = id
	}
	return collection, systems, nil
}

// readStrict is body read as redfish.Strict reads it into a T, which is empty when the body is refused, whole.
func readStrict[T any](body []byte) T {
	var v T
	if redfish.Strict(body, len(body), &v) != nil {
		var none T
		return none
	}
	return v
}

// nameOf is the top-level Name of body, matched with case; none when the body names it twice or not as text.
func nameOf(body []byte) string {
	return readStrict[struct{ Name string }](body).Name
}

// readable is a Systems link the run reads: a path under /redfish/ without a fragment.
func readable(id string) bool {
	return strings.HasPrefix(id, "/redfish/") && !strings.Contains(id, "#")
}

// rootCollections are the Systems and Chassis collections a service root's body names, each by the @odata.id of its link.
// A root that is not read strictly names neither, and a member that is no link names none.
func rootCollections(body []byte) (systems, chassis string) {
	var top struct{ Systems, Chassis jsontext.Value }
	if redfish.Strict(body, len(body), &top) != nil {
		return "", ""
	}
	id := func(v jsontext.Value) string {
		var link struct {
			ID string `json:"@odata.id"`
		}
		if redfish.Strict(v, len(v), &link) != nil {
			return ""
		}
		return link.ID
	}
	return id(top.Systems), id(top.Chassis)
}
