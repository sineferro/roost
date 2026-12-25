// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package machinefile

// parse is parseFile, which a test replaces to hold a parse under way.
var parse = parseFile
