// SPDX-License-Identifier: BSD-3-Clause

// Package naming is the grammar of the names in a roost and in a capture of one: a letter or a digit, then letters, digits,
// dots, underscores and hyphens. Such a name is a file's or a directory's as it stands, and is safe to show.
package naming

import (
	"regexp"
	"strings"
)

var form = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Valid says whether s names a family, a machine, a scenario, a capture, or a platform and its controllers, levels and
// bundles: at most 128 characters. One rule for them all lets a roost name whatever a capture is tagged with.
func Valid(s string) bool { return len(s) <= 128 && form.MatchString(s) }

// ValidShort says whether s names what is written inside a line of something else, as a tool, a role and a parameter are:
// at most 64 characters.
func ValidShort(s string) bool { return len(s) <= 64 && form.MatchString(s) }

var sanitizerForm = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidSanitizer says whether s names a file of a sanitizer's rules: at most 64 lower case letters, digits, underscores and
// hyphens.
func ValidSanitizer(s string) bool { return sanitizerForm.MatchString(s) }

// ValidFile says whether file is a valid name and the extension of a YAML file.
func ValidFile(file string) bool {
	name, ok := strings.CutSuffix(file, ".yaml")
	return ok && Valid(name)
}
