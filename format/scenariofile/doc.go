// SPDX-License-Identifier: BSD-3-Clause

// Package scenariofile is the scenario file of a roost: the steps a client and an operator make against a machine, and what
// each must be answered. Read reads one and refuses what no machine could run; whether the machines, families and tools of
// a roost can is the check of the roost. It fills in what a machine gives a scenario too: the values of its placeholders,
// the bodies made of them, and its schedule.
package scenariofile
