// SPDX-License-Identifier: BSD-3-Clause

package importer

import (
	"slices"
	"strings"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/platform/profile"
)

// Headers are hs as the wire writes them.
func Headers(hs []Header) []wire.Header {
	out := make([]wire.Header, len(hs))
	for i, h := range hs {
		out[i] = wire.Header{Name: h.Name, Value: h.Value}
	}
	return out
}

// General is a head without the headers that describe the one resource it was captured with.
func General(hs []wire.Header) []wire.Header {
	return slices.DeleteFunc(hs, func(h wire.Header) bool {
		switch strings.ToLower(h.Name) {
		case "etag", "allow", "link":
			return true
		}
		return false
	})
}

var classes = map[profile.Form]BodyClass{profile.Page: FormHTML, profile.Empty: FormEmpty,
	profile.Redfish: FormRedfish}

// FormClass is the class a captured failure has when its body takes form f.
func FormClass(f profile.Form) BodyClass { return classes[f] }

// FormOf is the profile's name for a captured failure's form, if it has one.
func FormOf(f BodyClass) (profile.Form, bool) {
	for p, i := range classes {
		if i == f {
			return p, true
		}
	}
	return 0, false
}
