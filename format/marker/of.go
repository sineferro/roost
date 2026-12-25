// SPDX-License-Identifier: BSD-3-Clause

package marker

import (
	"encoding/json/v2"
	"errors"
	"regexp"
	"strings"
)

// MaxLine is the most bytes a marker line holds.
const MaxLine = 4 << 10

var errNoTool = errors.New("marker: no tool named")

// Of reads the tool and the version from a marker line. It is the only way to match a marker to a tool.
func Of(data []byte) (Tool, string, error) {
	text, err := textOf(data)
	if err != nil {
		return Tool{}, "", err
	}
	return Parse(text)
}

// Text is the text by which a marker line names its tool and version, "" where data is no marker line.
func Text(data []byte) string {
	text, _ := textOf(data)
	return text
}

func textOf(data []byte) (string, error) {
	var m struct {
		Unsanitized int    `json:"unsanitized"`
		Tool        string `json:"tool"`
		Format      int    `json:"format"`
		Created     string `json:"created"`
	}
	if len(data) > MaxLine {
		return "", errors.New("marker: line too long")
	}
	if err := json.Unmarshal(data, &m, json.RejectUnknownMembers(true)); err != nil {
		return "", errors.New("marker: not a marker line")
	}
	return m.Tool, nil
}

// Parse splits the text a tool records, its name and the version of its build, as Name makes it, or as a tyto from before
// roost was a program of its own did, which named the same tools after itself.
func Parse(text string) (Tool, string, error) {
	named, ok := strings.CutPrefix(text, "roost ")
	if !ok {
		if named, ok = strings.CutPrefix(text, "tyto "); !ok {
			return Tool{}, "", errNoTool
		}
	}
	for _, t := range []Tool{Capture, Record, Fixtures, Sanitize} {
		if v, ok := strings.CutPrefix(named, t.name+" "); ok {
			if v == "" || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
				break
			}
			return t, v, nil
		}
	}
	return Tool{}, "", errNoTool
}

// The versions by which a tool names its build: Go's version of a module, which is unknown, a release, a pre-release as this
// project tags them, or a commit between two, with +dirty for a changed work tree; and the stamps of a tyto from before
// roost was a program of its own, its last release and a commit cut to seven digits.
const (
	number  = `(0|[1-9][0-9]{0,2})`
	release = `v` + number + `\.` + number + `\.` + number
	pre     = `(alpha|beta|rc)\.` + number
	when    = `20[0-9]{2}(0[1-9]|1[0-2])(0[1-9]|[12][0-9]|3[01])([01][0-9]|2[0-3])[0-5][0-9][0-5][0-9]`
	module  = `(unknown|` + release + `(-` + pre + `|-((` + pre + `\.)?0\.)?` + when + `-[0-9a-f]{12})?(\+dirty)?)`
	stamp   = `(` + release + `-)?[0-9a-f]{7}(-dirty)?`
)

var ours = regexp.MustCompile(`^(roost (capture|record|fixtures|sanitize) ` + module +
	`|tyto (capture|record|fixtures|sanitize) ((roost/)?` + module + `|` + stamp + `))$`)

// Ours says whether text is, to its end, what a tool writes to name itself and its version, so that it tells nothing else.
// It is stricter than Parse, which takes any version, as a reader has no use for one that is not.
func Ours(text string) bool { return ours.MatchString(text) }

// Here says whether text is what this tool writes in this very build of roost, so that what it marks can be gone on with.
func (t Tool) Here(text string) bool { return text == t.Name() }

// Made reports whether data is a marker line this tool wrote, of any version.
func (t Tool) Made(data []byte) bool {
	got, _, err := Of(data)
	return err == nil && got == t
}
