// SPDX-License-Identifier: BSD-3-Clause

// Package layoutfile is where things are: the parts in a machine, the machines in a rack and the racks in a hall, each a file
// that names what the one below it describes, and what air and coolant pass in which order. It knows no platform: what a
// layout is held to is handed in.
//
// A rack and a hall may say more of how air and coolant get through them, for a program that works out heat: their Physics.
//
// All lengths are millimetres, in one frame at every level. Stand in front of a thing and look at it: x goes right, y up and z
// away from you, from the lower left front corner. A hall is seen from its south side, so there x is east and z north.
package layoutfile
