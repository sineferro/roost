// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/sha256"
	"net/url"
	"strings"

	"github.com/sineferro/roost/internal/rules"
)

// maxPassedPaths is the most names of paths that a run holds until it knows which of them it tells of.
const maxPassedPaths = 10000

// pathName is a name in a path that is no component's, and the place where the run first met it.
type pathName struct {
	file, field, text string
	count             int
}

// absentName is the name that a capture's probes ask for, as no BMC has it.
const absentName = "TytoProbeAbsent"

// treeRoot starts the path of a resource, wherever in a string it stands.
const treeRoot = "/redfish/"

// requestPaths are the fields of a line file that hold a path, whatever tree it is of.
var requestPaths = map[string]bool{"url": true, "from": true, "raw": true, "path": true, "rawPath": true}

// paths takes the names in the paths that the string v of any file holds, each once in a run, whatever holds the path: a link
// of a body, a request's URL or a header, which may hold several. The names of schemas and registries, of an OEM's own
// resources and of actions are their makers'.
func (j *jsonScan) paths(js rules.Leaf, v string) {
	if j.s.opts.passed == nil || j.raw {
		return
	}
	member := memberOf(js.Names, js.Index)
	at := strings.Index(v, treeRoot)
	if at < 0 && !j.body && requestPaths[member] && strings.HasPrefix(v, "/") {
		at = 0
	}
	for at >= 0 {
		v = v[at:]
		end := strings.IndexAny(v, "?# \t\r\n<>\"';,")
		if end < 0 {
			end = len(v)
		}
		if !verbatimURL(v[:end]) {
			j.path(member, v[:end])
		}
		v = v[end:]
		at = strings.Index(v, treeRoot)
	}
}

// path takes the names in one path, which member holds.
func (j *jsonScan) path(member, path string) {
	last, oem := "", false
	for seg := range strings.SplitSeq(path, "/") {
		if last == "Actions" {
			return
		}
		name, err := url.PathUnescape(seg)
		if err != nil {
			name = seg
		}
		own := last == "Oem" || oem && schemaName.MatchString(name) && !numbered(name)
		switch {
		case own, name == "", name == absentName, componentName(name), last == "Entries" && digitsOnly(name), j.known(name):
		default:
			j.s.opts.passed.pathName(j.file, member, name)
		}
		oem, last = oem || last == "Oem", name
	}
}

// known says whether v holds what the run replaced elsewhere. That is a finding, which no report quotes.
func (j *jsonScan) known(v string) bool {
	return j.s.opts.originals != nil && len(j.s.opts.originals(v, false)) > 0
}

func (p *passing) pathName(file, field, name string) {
	i, met := p.inPaths[name]
	switch {
	case met:
	case len(p.paths) >= maxPassedPaths || p.pathBytes+len(name) > maxPassedBytes:
		p.leave([2]string{fileGroup(file)}, passedKey{file: fileGroup(file), sum: sha256.Sum256([]byte(name))}, plain)
		return
	default:
		i = len(p.paths)
		p.inPaths[name] = i
		p.pathBytes += len(name)
		p.paths = append(p.paths, pathName{file, field, name, 0})
	}
	p.paths[i].count++
}

// settle tells of the names of paths, once the run has met them all: of those that are no pseudonym of drawn, nor told of
// already where a member holds one.
func (p *passing) settle(drawn []string) {
	made, told := make(map[string]bool, len(drawn)), make(map[string]bool, len(p.held))
	for _, d := range drawn {
		made[strings.ToLower(d)] = true
	}
	for _, t := range p.held {
		told[t.Text] = true
	}
	for _, n := range p.paths {
		if told[n.text] || !besideName(n.text) && componentName(withoutDrawn(n.text, made)) {
			continue
		}
		p.tellOf(n.file, n.field, n.text, n.count)
	}
}

// maxNameParts is the most parts between signs that a name of a path is searched for pseudonyms by.
const maxNameParts = 32

// withoutDrawn is name with a space for each pseudonym of made that stands in it between signs.
func withoutDrawn(name string, made map[string]bool) string {
	low := strings.ToLower(name)
	if len(low) != len(name) {
		return name
	}
	starts, ends := []int{0}, []int{}
	for i := range len(low) {
		if strings.IndexByte("_-.: ", low[i]) >= 0 && len(starts) < maxNameParts {
			starts, ends = append(starts, i+1), append(ends, i)
		}
	}
	ends = append(ends, len(low))
	out := []byte(name)
	for i := 0; i < len(starts); i++ {
		for k := len(ends) - 1; k >= i; k-- {
			if made[low[starts[i]:ends[k]]] {
				copy(out[starts[i]:ends[k]], strings.Repeat(" ", ends[k]-starts[i]))
				i = k
				break
			}
		}
	}
	return string(out)
}
