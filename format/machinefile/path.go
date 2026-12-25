// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"net/url"
	"regexp"
	"strings"
)

// maxPath is the most bytes of a resource's path.
const maxPath = 2 << 10

// PathOK says whether p is a path a machine may hold a resource at, which PathFault finds nothing in.
func PathOK(p string) bool { return PathFault(p) == "" }

// PathFault is why p is no path a machine may hold a resource at, in fixed words, and "" for one that is: under /redfish,
// within its length, with no empty segment, fragment, query, space, backslash or non-ASCII byte, and no segment that is, or
// once decoded holds, a dot, a slash or a backslash.
func PathFault(p string) string {
	under, ok := strings.CutPrefix(p, "/redfish")
	switch {
	case len(p) > maxPath:
		return "a path over 2 KiB"
	case !ok || under != "" && under[0] != '/' && under[0] != '?' && under[0] != '#':
		return "a path outside /redfish"
	case strings.ContainsAny(p, "?#"):
		return "a path with a query or a fragment"
	case strings.ContainsFunc(p, func(r rune) bool { return r <= ' ' || r >= 0x7f || r == '\\' }):
		return "a path with a space, a backslash or a byte outside printable ASCII"
	}
	for i, seg := range strings.Split(under, "/") {
		if i == 0 {
			continue
		}
		switch u, err := url.PathUnescape(seg); {
		case seg == "":
			return "a path with an empty segment"
		case err != nil:
			return "a path with an escape that is none"
		case u == "." || u == "..":
			return "a path with a dot segment"
		case encodedSeparator.MatchString(seg):
			return "a path with an escaped slash, backslash or dot"
		}
	}
	return ""
}

var encodedSeparator = regexp.MustCompile(`(?i)%(2f|5c|2e)`)
