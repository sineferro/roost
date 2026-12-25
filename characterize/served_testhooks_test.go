// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package characterize

import (
	"errors"
	"testing"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/authortest"
)

// A run reads what each capture shows of identities once, for its gaps, its proposals and those of the captures beside it, and
// not at all where no row names a part.
func TestIdentitiesReadOnce(t *testing.T) {
	const set, hardware = "platforms/scaf/controllers/bmc/L1.yaml", "platforms/scaf/hardware.yaml"
	calls := 0
	was := identitiesIn
	t.Cleanup(func() { identitiesIn = was })
	identitiesIn = func(rs []quantity.Resource) quantity.Shown { calls++; return was(rs) }
	dir := authortest.Empty(t)
	authortest.Probed(t, dir, "", "integrity", "cap")
	if _, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
		t.Fatalf("Scaffold = %v", err)
	}
	authortest.Probed(t, dir, "", "integrity", "other")
	authortest.Edit(t, dir, set, "captures:\n", "captures:\n  - sanitized: other\n    states: [second]\n")
	authortest.Edit(t, dir, hardware, "\npower:\n", "\ncomponents:\n  accel1:\n    kind: accelerator\npower:\n")
	proposed := func() (rows int) {
		all, err := Propose(Request{Roost: dir})
		if err != nil {
			t.Fatalf("Propose = %v", err)
		}
		for _, p := range all {
			for _, f := range p.Fragments {
				if f.Class == Identity && f.Value != nil {
					rows++
				}
			}
		}
		return rows
	}
	if rows := proposed(); rows != 0 || calls != 0 {
		t.Errorf("%d rows proposed and %d reads of a tree that names no part, want none", rows, calls)
	}
	authortest.Edit(t, dir, set, "stated:\n", "stated:\n  - at: /redfish/v1/Systems/1/Processors/Accel1#/SerialNumber\n"+
		"    source: q:accel1.serial\n")
	if rows := proposed(); rows != 2 || calls != 2 {
		t.Errorf("%d rows proposed and %d reads, want 2 rows and one read of each of the 2 captures", rows, calls)
	}
}

// What a run read of a capture for rows that name no part serves none for rows that do, whose identities count to the bound.
func TestServedNamed(t *testing.T) {
	const place = "/redfish/v1/Chassis/1/NetworkAdapters/Nic1/NetworkDeviceFunctions/2#/InfiniBand/PermanentPortGUID"
	dir := authortest.Empty(t)
	authortest.Probed(t, dir, "", "integrity", "cap")
	run := func() *proposer {
		p := &proposer{o: &opened{req: Request{Roost: dir}}}
		t.Cleanup(func() { p.reads.roost.Close() })
		return p
	}
	p := run()
	for _, named := range []bool{false, true} {
		if s, err := p.served(platform.Capture{Sanitized: "cap"}, named); err != nil || s.places[place] != named {
			t.Fatalf("served = %v, holding the GUID's place: %v, want %v", err, s != nil && s.places[place], named)
		}
	}
	defer func(was int) { maxServed = was }(maxServed)
	maxServed = p.reads.held
	if _, err := run().served(platform.Capture{Sanitized: "cap"}, false); err != nil {
		t.Fatalf("served = %v within the bound", err)
	}
	p = run()
	p.r().shows.held = maxServed
	if _, err := p.served(platform.Capture{Sanitized: "cap"}, false); !errors.Is(err, ErrBounds) {
		t.Errorf("served = %v, want the bound that what is shown counts to", err)
	}
}

// What captures show of identities is counted once each, and kept no further than the bound of what a run holds.
func TestShowsBound(t *testing.T) {
	defer func(was int) { maxServed = was }(maxServed)
	rs := []quantity.Resource{{Path: "/r", Body: []byte(`{"@odata.type": "#Drive.v1_0_0.Drive", "PartNumber": "SYN-1"}`)}}
	one := quantity.ShownIn(rs).Bytes()
	maxServed = one
	s := &shows{}
	for _, c := range []struct {
		name       string
		held, kept int
	}{{"a", one, 1}, {"a", one, 1}, {"b", 2 * one, 1}} {
		if v := s.of(c.name, rs); len(v) != 1 || s.held != c.held || len(s.by) != c.kept {
			t.Errorf("%s: %d shown, %d bytes held, %d kept; want 1, %d and %d", c.name, len(v), s.held, len(s.by), c.held, c.kept)
		}
	}
}
