// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package machinefile

// parse is parseFile, whose calls a test holds under way.
func parse(data []byte) (reading, error) {
	return parseFile(data)
}
