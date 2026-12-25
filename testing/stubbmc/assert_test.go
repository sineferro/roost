// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/sineferro/roost/testing/stubbmc"
)

func TestConnectionAssertions(t *testing.T) {
	t.Run("T-STUB-207", func(t *testing.T) {
		s, d := start(t, mockupScript())
		var held []*tls.Conn
		for conn := 1; conn <= 3; conn++ {
			held = append(held, dial(t, s.Addr()))
			waitEvents(t, s, "an open", sawEvent(conn, stubbmc.EventOpen))
		}
		d.Advance(5 * time.Second)
		held[1].Close()
		waitEvents(t, s, "the close", sawEvent(2, stubbmc.EventClose))
		dial(t, s.Addr())
		events := waitEvents(t, s, "a fourth open", sawEvent(4, stubbmc.EventOpen))

		mustHold(t, "MaxConcurrent(3), the fourth opened after a close", stubbmc.MaxConcurrent(events, 3))
		mustBreak(t, "MaxConcurrent(2)", stubbmc.MaxConcurrent(events, 2))
		mustHold(t, "ClosedWithin 5s of the start", stubbmc.ClosedWithin(events, 2, epoch, 5*time.Second))
		mustBreak(t, "ClosedWithin a nanosecond less", stubbmc.ClosedWithin(events, 2, epoch, 5*time.Second-time.Nanosecond))
		mustBreak(t, "ClosedWithin from after the close",
			stubbmc.ClosedWithin(events, 2, epoch.Add(5*time.Second+time.Nanosecond), time.Hour))
		mustBreak(t, "ClosedWithin for a connection still open", stubbmc.ClosedWithin(events, 1, epoch, time.Hour))
	})

	t.Run("on a built log", func(t *testing.T) {
		at := func(s int) time.Time { return epoch.Add(time.Duration(s) * time.Second) }
		events := []stubbmc.ConnEvent{
			{ConnID: 1, Kind: stubbmc.EventOpen, At: at(0)},
			{ConnID: 2, Kind: stubbmc.EventOpen, At: at(0)},
			{ConnID: 2, Kind: stubbmc.EventClose, At: at(1), By: stubbmc.SideStub},
			{ConnID: 3, Kind: stubbmc.EventOpen, At: at(2)},
			{ConnID: 1, Kind: stubbmc.EventClose, At: at(3), By: stubbmc.SideClient},
		}
		mustHold(t, "MaxConcurrent(2), a stub-side close freeing a place", stubbmc.MaxConcurrent(events, 2))
		mustBreak(t, "MaxConcurrent(1) over connections that never handshake", stubbmc.MaxConcurrent(events, 1))
		mustHold(t, "ClosedWithin 0 from the close itself", stubbmc.ClosedWithin(events, 2, at(1), 0))
	})
}
