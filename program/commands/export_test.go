// SPDX-License-Identifier: BSD-3-Clause

package commands

// SetMaxPlantBytes sets the most bytes that a plant is printed in, until the function it returns restores them.
func SetMaxPlantBytes(n int) func() {
	was := maxPlantBytes
	maxPlantBytes = n
	return func() { maxPlantBytes = was }
}
