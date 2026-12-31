// SPDX-License-Identifier: BSD-3-Clause

// Package signal is the grammar of a platform's signals: it parses their definitions to the graph a simulator evaluates.
//
// A definition is one expression:
//
//	def    = expr | "counter" "(" expr ")" | "hysteresis" "(" expr "," number ")" | fixed
//	expr   = number | name | call | on | past | table
//	call   = ("sum" | "noise" | "max" | "min") "(" expr { "," expr } ")"
//	on     = "on" "(" region "," expr "," expr ")"
//	past   = "past" "(" limit "," expr "," expr ")"
//	table  = "table" "(" expr "," point "," point { "," point } ")"
//	point  = number ":" number
//	number = ["-"] 1-9 digits ["." 1-6 digits]
//	name   = a signal id
//	region = a region's key, such as host.power
//	limit  = a signal's id, a dot and one of its limits, such as gpu1.temp0.upper-critical
//	fixed  = ["-"] digit but 0 ["." 1-16 digits] ("e" | "E") ["+" | "-"] 1-3 digits
//
// sum adds its arguments, max is the most of them and min the least. noise(x, a) is x plus a draw in [-a, a], in steps of the
// finest decimal x or a is written with; a is a number, and a signal has at most one draw a tick. on is its first value while
// the region is on and its second while it is not; it counts as a call of three arguments. A value keeps the most decimals of
// what it is made from.
//
// past is its first value while the signal's reading is past the limit, as the tick before left it, and its second while it is
// not. It reads the tick before, so a signal may have it that the limited one reads: a part that is hot draws less, and cools.
//
// table is a curve through 2 to 20 points, as that by which a fan goes: at the first number of a point it is the second, between
// two points it is on the line from one to the other, and outside of them all it is that of the nearest. The first numbers rise,
// and the second never fall. It has the decimals of its second numbers, whatever those of what it goes by, and is rounded to
// them.
//
// A signal that reads one with no reading has none either, but for two that err to the safe side. A table where what it goes by
// is missing is at its last point, which is its most: a fan whose sensor is lost turns faster and never slower. A min is the
// least of those of its arguments that have a value: of two caps the one that is left still holds.
//
// hysteresis(x, h) is x once x is above what the signal last read, or below it by more than h, and else what it last read. So a
// table that goes by such a signal rises at once, and waits before it falls. It is a whole definition, as counter is, since what
// it goes on from is the signal's own reading.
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
