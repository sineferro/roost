// SPDX-License-Identifier: BSD-3-Clause

//go:build !race

package e2e_test

// raceRoom is how many times more a run may allocate for the race detector, under which pools drop much of what they hold.
const raceRoom = 1
