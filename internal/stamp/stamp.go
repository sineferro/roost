// SPDX-License-Identifier: BSD-3-Clause

// Package stamp holds what the sanitizer's stamps on a capture and on a trace have in common.
package stamp

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxRuleFiles is the most rule files a stamp names.
const MaxRuleFiles = 64

// RuleFile is a rule file a run applied: its name, the version it declares and the digest of its bytes.
type RuleFile struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Digest says whether s is a SHA-256 in lower-case hex.
func Digest(s string) bool { return digest.MatchString(s) }

// Text says whether s is a text a stamp may hold: some, of printable characters.
func Text(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Valid says whether a stamp may name sanitizer as the build that ran and files as the rule files it applied.
func Valid(sanitizer string, files []RuleFile) bool {
	if !Text(sanitizer) || len(files) > MaxRuleFiles {
		return false
	}
	for _, f := range files {
		if !Text(f.Name) || f.Version < 0 || !Digest(f.SHA256) {
			return false
		}
	}
	return true
}
