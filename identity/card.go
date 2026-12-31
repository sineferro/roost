// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"slices"

	"github.com/sineferro/libhootl/hwid"
)

// maxMoves bounds the moves tried again for one maker's addresses. Those that the last leaves taken are drawn each by itself.
const maxMoves = 64

// moved is the pseudonym of the MAC address mac where distances are kept: by the first move, drawn from the key and the
// maker's prefix alone, that leaves all of that prefix free.
func (d *drawer) moved(mac, oui string) string {
	a, _ := hwid.Digits(mac).Address()
	by, has := d.moves[a.Maker]
	for n := 0; !has; n++ {
		b := newStream(d.key, n, "move", a.Maker).bytes(3)
		by = hwid.Move{Maker: oui, By: uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])}
		has = n == maxMoves || !slices.ContainsFunc(d.cards[a.Maker], func(x hwid.CardAddress) bool {
			return !d.free(x.Moved(by))
		})
	}
	d.moves[a.Maker] = by
	return string(a.Moved(by).Digits())
}

// free says whether a card may be given a: neither it nor a GUID made from it is an original or held elsewhere.
func (d *drawer) free(a hwid.CardAddress) bool {
	held := func(c Class, digits hwid.Digits) bool {
		return d.originals[string(digits)] || d.o.Taken != nil && d.o.Taken(c, string(digits))
	}
	mac := a.Digits()
	return !held(MAC, mac) && !slices.ContainsFunc(mac.GUIDs(), func(g hwid.Digits) bool { return held(Serial, g) })
}
