// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"fmt"
	"slices"
	"strconv"
)

const (
	countDigits = 6 // the last digits of an address, by which a maker counts
	counts      = 1 << (4 * countDigits)
	// maxMoves bounds the moves tried again for one maker's addresses. Those that the last leaves taken are drawn each by itself.
	maxMoves = 64
)

// CardAddress is a MAC address, or a GUID, which is the MAC address that it is made from where it has 0300 or fffe in its
// middle: what the maker has before its count, and the count. A UUID is all maker, as no other is counted from it. A move is one
// too: the maker that it leads to, and how far.
type CardAddress struct {
	Maker string
	Count uint32
}

// CardAddressIn is the address in digits, as Digits gives them, which are made from it as like is from its own. There is none
// where they are not.
func CardAddressIn(digits, like string) (CardAddress, bool) {
	if len(digits) != len(like) || len(digits) < MACDigits {
		return CardAddress{}, false
	}
	if len(digits) == UUIDDigits {
		return CardAddress{Maker: digits}, true
	}
	maker, count := digits[:len(digits)-countDigits], digits[len(digits)-countDigits:]
	if middle := middleOf(like); middle != "" {
		if middleOf(digits) != middle {
			return CardAddress{}, false
		}
		maker = turned(maker[:MACDigits-countDigits], like)
	}
	n, err := strconv.ParseUint(count, 16, 32)
	return CardAddress{maker, uint32(n)}, err == nil
}

// As is the digits that are made from a as like is from its own address.
func (a CardAddress) As(like string) string {
	if middle := middleOf(like); middle != "" {
		a.Maker = turned(a.Maker, like) + middle
	}
	return a.String()
}

func (a CardAddress) String() string {
	if len(a.Maker) == UUIDDigits {
		return a.Maker
	}
	return fmt.Sprintf("%s%0*x", a.Maker, countDigits, a.Count)
}

// Moved is a after a move. The count goes round, so the maker is always the one that the move leads to.
func (a CardAddress) Moved(by CardAddress) CardAddress {
	return CardAddress{by.Maker, (a.Count + by.Count) % counts}
}

// From is the move that led to a from the count was.
func (a CardAddress) From(was uint32) CardAddress {
	return CardAddress{a.Maker, (a.Count - was) % counts}
}

// middleOf is what a GUID that is made from a MAC address has in the middle of that, "" for any other number.
func middleOf(digits string) string {
	if len(digits) == GUIDDigits && (digits[6:10] == "0300" || digits[6:10] == "fffe") {
		return digits[6:10]
	}
	return ""
}

// turned is maker with the bit of a locally administered address turned, if like is an EUI-64 that has it set: a maker's own
// address has it clear.
func turned(maker, like string) string {
	const bit = 2
	if middleOf(like) != "fffe" || hexVal(like[1])&bit == 0 {
		return maker
	}
	return maker[:1] + string(hexDigit[hexVal(maker[1])^bit]) + maker[2:]
}

// moved is the pseudonym of the MAC address mac where distances are kept: by the first move, drawn from the key and the
// maker's prefix alone, that leaves all of that prefix free.
func (d *drawer) moved(mac, oui string) string {
	a, _ := CardAddressIn(mac, mac)
	by, has := d.moves[a.Maker]
	for n := 0; !has; n++ {
		b := newStream(d.key, n, "move", a.Maker).bytes(3)
		by = CardAddress{oui, uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])}
		has = n == maxMoves || !slices.ContainsFunc(d.cards[a.Maker], func(x CardAddress) bool { return !d.free(x.Moved(by)) })
	}
	d.moves[a.Maker] = by
	return a.Moved(by).String()
}

// free says whether a card may be given a: neither it nor a GUID made from it is an original or held elsewhere.
func (d *drawer) free(a CardAddress) bool {
	held := func(c Class, digits string) bool {
		return d.originals[digits] || d.o.Taken != nil && d.o.Taken(c, digits)
	}
	mac := a.String()
	return !held(MAC, mac) && !slices.ContainsFunc(GUIDsOf(mac), func(g string) bool { return held(Serial, g) })
}
