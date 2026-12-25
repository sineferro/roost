// SPDX-License-Identifier: BSD-3-Clause

// Package yamlfile is the one bounded reader every YAML input goes through. A refusal is one of its
// kinds, matched with errors.Is, with the line and the key of the file that is refused and what is read there: who reads it
// wrote the file. It quotes no value, as one may be a password. It lists the directories a loader reads within a bound too.
package yamlfile
