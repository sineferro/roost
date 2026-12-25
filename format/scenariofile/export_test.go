// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

// SetFile sets the bytes of a scenario file, until the function it returns restores it.
func SetFile(n int) func() {
	was := maxFile
	maxFile = n
	return func() { maxFile = was }
}
