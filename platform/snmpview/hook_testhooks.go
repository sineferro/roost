// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package snmpview

var readHook = func() {}

// CountReads is how many instances are looked for in a document while f runs.
func CountReads(f func()) (n int) {
	was := readHook
	readHook = func() { n++ }
	defer func() { readHook = was }()
	f()
	return n
}
