// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"strings"

	"github.com/sineferro/roost/format/machinefile"
)

// PathOK says whether p is a path a scenario may send to: under /redfish, within its length, with no empty segment bar
// one trailing slash (a client sends a read so), fragment, space, backslash or non-ASCII byte, and no segment that is,
// or once decoded holds, a dot, a slash or a backslash. One query may follow the path, as the client writes it, so the
// capture is asked for exactly that one: not empty, of printable ASCII, with no fragment or second question mark.
// The loader checks it with each placeholder stood for by a word, and the engine again after substitution.
func PathOK(p string) bool { return pathFault(p) == "" }

const longPath = "a path over 2 KiB"

// pathFault is why p is not a path PathOK takes, "" for one that is.
func pathFault(p string) string {
	path, query, asked := strings.Cut(p, "?")
	why := machinefile.PathFault(strings.TrimSuffix(path, "/"))
	switch {
	case len(p) > maxPathText:
		return longPath
	case why != "":
		return why
	case asked && query == "":
		return "a path with an empty query"
	case asked && !queryOK(query):
		return "a query with a space, a ?, a # or a byte outside ASCII"
	}
	return ""
}

// DefectPathOK says whether p names the answers a capture holds a defect in: a path a machine may hold, and one query at
// most, which names one answer there, with no fragment, space or byte outside ASCII.
func DefectPathOK(p string) bool {
	path, query, asked := strings.Cut(p, "?")
	return machinefile.PathOK(path) && len(p) <= maxPathText && (!asked || queryOK(query))
}

// queryOK says whether q is a query that names one answer: not empty, of printable ASCII, with no fragment or second
// question mark.
func queryOK(q string) bool {
	return q != "" && !strings.ContainsFunc(q, func(r rune) bool { return r <= ' ' || r >= 0x7f || r == '#' || r == '?' })
}
