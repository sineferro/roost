// SPDX-License-Identifier: BSD-3-Clause

// Package statekey is how a roost names one piece of a machine's state, as the source of a stated row and a platform's initial
// state do, and the words a Redfish surface shows for what the machine holds there. What the state does is the simulator's.
//
// NumberKind.Fits is what may be a number of a part. A simulator refuses an act that states any other, and whoever writes such
// an act has to know that before.
package statekey
