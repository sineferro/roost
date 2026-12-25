// SPDX-License-Identifier: BSD-3-Clause

// Package roostdir is the layout of a roost: a directory holding one site's characterization data, its families,
// platform trees, machines, scenarios and tools, beside its captures. Init makes one, Open opens one, and Checked reads
// all that one holds, each file against the others. What a machine, a scenario and a tool are is in machinefile,
// scenariofile and toolfile.
//
// The Go packages of this module carry no compatibility promise yet: a release may change any of them.
package roostdir
