// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

// BootState says whether the machine may hold state as the boot progress of computer, as it may not a surface's form of one of
// its own words.
func BootState(computer, state string) bool {
	return statekey.Own(statekey.Region(computer, statekey.BootProgress), state) == nil
}

// progressPlaces are where a system shows its boot progress, and the region of its computer each place shows.
var progressPlaces = []struct{ pointer, region string }{{"/BootProgress/LastState", statekey.BootProgress},
	{"/BootProgress/LastStateTime", statekey.BootProgressSince}}

// RowsLeft is how many more rows a bundle whose sets state rows may state before a binding reads them past the bound on
// stated rows: the bound, less the rows, and less the boot progress rows each row of a system's power may derive.
func RowsLeft(rows []platform.StatedRow) int {
	n := len(rows)
	for _, r := range rows {
		if progressing(r) {
			n += len(progressPlaces)
		}
	}
	return rowBound() - n
}

// progressing says whether r may derive boot progress rows: a row of a system's PowerState whose source is a computer's
// power.
func progressing(r platform.StatedRow) bool {
	sys, power := strings.CutSuffix(r.At, "#/PowerState")
	k, _ := statekey.Parse(r.Source)
	id, system := strings.CutPrefix(sys, "/redfish/v1/Systems/")
	id = strings.TrimSuffix(id, "/")
	return power && system && id != "" && !strings.Contains(id, "/") && k.Class() == statekey.RegionKey &&
		k.Name() == statekey.PowerRegion
}

// progressRows bind each system's boot progress, at the places its capture shows it, to its computer's: the last
// state to the computer's boot progress, and when it was reached to the instant the machine stamps. A system is the
// path of a stated PowerState row whose computer has a boot progress; a place the platform states already is its own.
func progressRows(rs []Resource, pl *platform.Platform, stated []platform.StatedRow) []platform.StatedRow {
	bodies := map[string][]byte{}
	for _, r := range rs {
		if _, ok := bodies[r.Path]; !ok {
			bodies[r.Path] = r.Body
		}
	}
	at := map[string]bool{}
	for _, r := range stated {
		at[r.At] = true
	}
	var out []platform.StatedRow
	for _, r := range stated {
		sys, _ := strings.CutSuffix(r.At, "#/PowerState")
		k, _ := statekey.Parse(r.Source)
		c := k.Owner()
		if !progressing(r) || !slices.Contains(pl.Hardware.Statechart[c].Regions, statekey.BootProgress) {
			continue
		}
		body, ok := bodies[sys]
		if !ok {
			continue
		}
		for _, p := range progressPlaces {
			if place := sys + "#" + p.pointer; !at[place] && shows(body, p.pointer) {
				out = append(out, platform.StatedRow{At: place, Stated: true, Source: statekey.Region(c, p.region).String()})
				at[place] = true
			}
		}
	}
	return out
}

func shows(body []byte, pointer string) bool {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return false
	}
	for _, seg := range strings.Split(pointer, "/")[1:] {
		o, ok := v.(map[string]any)
		if !ok {
			return false
		}
		v = o[seg]
	}
	_, ok := v.(string)
	return ok
}
