// SPDX-License-Identifier: BSD-3-Clause

// Package machinefile is the machine file of a roost. A machine is the oracle a test builds its fixture from: its
// resources and the way its BMC answers, as plain data, each resource there in the variants its condition on the machine's
// switches selects. Read reads one, Expand is one in a variant, and Serve and Records are what that variant answers. It
// also has the JSON values that hand-written files hold, their members in order and their numbers as written.
package machinefile
