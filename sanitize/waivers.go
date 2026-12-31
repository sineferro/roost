// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// waiversVersion is the version of a waiver file.
const waiversVersion = 2

// maxList is the most bytes a denylist or a waiver file holds.
const maxList = 1 << 20

// Waiver is one entry of a waiver file: the finding it waives, by its place (file, pointer, offset in the value and
// matcher), and why. A credential finding's waiver also gives the member name the value is under and its length,
// and waives only a value that matches both. That of the texts that a report does not show gives as its length how many of them
// may hold a secret, and waives no more. That of a text that may be the login of a URL gives its length too, and leaves the text
// hidden. With the finding's URL it holds for that text alone. Only with NotLogin besides does it say that the text is no login,
// and the run then reads the URL as any other.
type Waiver struct {
	File     string `json:"file"`
	Pointer  string `json:"pointer"`
	Offset   int    `json:"offset"`
	Matcher  string `json:"matcher"`
	Name     string `json:"name,omitzero"`
	Length   int    `json:"length,omitzero"`
	URL      string `json:"url,omitzero"`
	NotLogin bool   `json:"notLogin,omitzero"`
	Reason   string `json:"reason"`
}

var (
	errList           = errors.New("sanitize: not a list file")
	errWaiversVersion = errors.New("the waiver file is of a version that this build does not read; a later release may")
)

// ParseWaivers reads a waiver file: its version line, then one waiver a line.
func ParseWaivers(data []byte) ([]Waiver, error) {
	if len(data) > maxList {
		return nil, errList
	}
	var out []Waiver
	headed := false
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if !headed {
			var h struct {
				Waivers int `json:"waivers"`
			}
			if json.Unmarshal(line, &h) == nil && h.Waivers > waiversVersion {
				return nil, errWaiversVersion
			}
			if err := decodeStrict(line, &h); err != nil || h.Waivers != waiversVersion {
				return nil, errList
			}
			headed = true
			continue
		}
		var w Waiver
		if err := decodeStrict(line, &w); err != nil ||
			w.Matcher != credMatcher && (w.Name != "" ||
				w.Length != 0 && w.Matcher != unseenMatcher && w.Matcher != loginMatcher) ||
			w.URL != "" && (w.Matcher != loginMatcher || w.Length == 0 || !markForm.MatchString(w.URL)) ||
			w.NotLogin && w.URL == "" {
			return nil, errList
		}
		out = append(out, w)
	}
	if !headed {
		return nil, errList
	}
	return out, nil
}

// ParseDenylist reads a denylist: one word a line.
func ParseDenylist(data []byte) ([]string, error) {
	if len(data) > maxList {
		return nil, errList
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if w := strings.TrimSpace(line); w != "" {
			out = append(out, w)
		}
	}
	return out, nil
}
