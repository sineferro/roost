// SPDX-License-Identifier: BSD-3-Clause

package machinefile

// Limits are the bounds a machine is read within: the bytes and the nodes of a file, and the entries of one mapping or
// sequence.
type Limits struct{ File, Nodes, Width int }

// DefaultLimits are the bounds a machine is read within.
func DefaultLimits() Limits { return Limits{maxFile, maxNodes, maxWidth} }

// SetLimits sets each bound l gives, leaving a zero one as it is, until the function it returns restores them.
func SetLimits(l Limits) func() {
	was := DefaultLimits()
	set := func(to *int, v int) {
		if v != 0 {
			*to = v
		}
	}
	set(&maxFile, l.File)
	set(&maxNodes, l.Nodes)
	set(&maxWidth, l.Width)
	return func() { maxFile, maxNodes, maxWidth = was.File, was.Nodes, was.Width }
}
