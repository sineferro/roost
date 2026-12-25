// SPDX-License-Identifier: BSD-3-Clause

// Package signal is the grammar of a platform's signals: it parses their definitions to the graph a simulator evaluates.
//
// A definition is one expression:
//
//	def    = expr | "counter" "(" expr ")" | fixed
//	expr   = number | name | call | on
//	call   = ("sum" | "noise") "(" expr { "," expr } ")"
//	on     = "on" "(" region "," expr "," expr ")"
//	number = ["-"] 1-9 digits ["." 1-6 digits]
//	name   = a signal id
//	region = a region's key, such as host.power
//	fixed  = ["-"] digit but 0 ["." 1-16 digits] ("e" | "E") ["+" | "-"] 1-3 digits
//
// sum adds its arguments. noise(x, a) is x plus a draw in [-a, a], in steps of the finest decimal x or a is
// written with; a is a number, and a signal has at most one draw a tick. on is its first value while the region
// is on and its second while it is not; it counts as a call of three arguments. A value keeps the most decimals
// of what it is made from.
//
// counter is a count: at each tick it adds its rate, where that is above zero, to what it last read. It is a whole
// definition, never a term of one, so nothing noises it; and since a count may reach the top of its range, a sum over
// one is refused.
//
// fixed is a value past what millionths hold, such as a very small error rate: the signal reads the definition's text as
// it is written, at every tick. The text is never worked out as a value, so no signal may read it. Its mantissa has the 17
// digits that tell any two float64 apart, its exponent is at most MaxExponent from zero, and a zero exponent has no minus,
// as nothing writes one.
package signal
