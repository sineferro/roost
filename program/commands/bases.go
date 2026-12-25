// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"fmt"
	"io"

	"github.com/sineferro/roost/sanitize"
)

// bases tells which outputs were sanitized with other built-in rules than this build has, by the names of the outputs.
type bases map[string]sanitize.Verdict

func (b bases) add(name string, v sanitize.Verdict) { b[name] = v }

// tell writes a line for those of an older base and one for those of a newer, each with their number where there are more.
func (b bases) tell(w io.Writer, command string) {
	var older, newer []sanitize.Verdict
	for _, v := range b {
		switch {
		case v.Base == 0:
		case v.Base < v.BuildBase:
			older = append(older, v)
		case v.Base > v.BuildBase:
			newer = append(newer, v)
		}
	}
	switch len(older) {
	case 0:
	case 1:
		fmt.Fprintf(w, "%s: the output was sanitized with base %d where this build has %d, so newer rules have not been "+
			"applied: sanitize it again from the raw capture\n", command, older[0].Base, older[0].BuildBase)
	default:
		fmt.Fprintf(w, "%s: %d outputs were sanitized with an older base than this build's %d, so newer rules have not been "+
			"applied: sanitize them again from the raw captures\n", command, len(older), older[0].BuildBase)
	}
	switch len(newer) {
	case 0:
	case 1:
		fmt.Fprintf(w, "%s: the output was sanitized with base %d, newer than this build's %d, so this build may look for less "+
			"than the run did: verify it with a later release\n", command, newer[0].Base, newer[0].BuildBase)
	default:
		fmt.Fprintf(w, "%s: %d outputs were sanitized with a newer base than this build's %d, so this build may look for less "+
			"than the runs did: verify them with a later release\n", command, len(newer), newer[0].BuildBase)
	}
}
