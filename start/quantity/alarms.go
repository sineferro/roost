// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/platform"
)

// CheckAlarmSets holds the properties that the alarm a of h sets to a capture, of which body gives the resource at a path:
// each has the type of the captured value, and none is at a place that bound says a row shows. It gives the indexes of those
// that the capture has at no place, which another capture of the platform may have. A captured null may become any value. A
// refusal names the place in the alarm.
func CheckAlarmSets(h *platform.Hardware, a platform.Alarm, body func(path string) ([]byte, bool),
	bound func(path, pointer string) bool) (nowhere []int, err error) {
	if len(a.Set) == 0 {
		return nil, nil
	}
	causes := h.Causes(a)
	for i, s := range a.Set {
		found := false
		refuse := func(at, why string) { err = cmp.Or(err, fmt.Errorf("/set/%d%s: %s", i, at, why)) }
		for _, k := range causes {
			path, pointer := s.Place(a, k)
			doc, held := body(path)
			if !held {
				continue
			}
			at, lacks := jsondoc.Locate(doc, pointer)
			if lacks != nil {
				continue
			}
			found = true
			switch was := kindOf(doc[at.Start]); {
			case bound(path, pointer):
				refuse("/at", "a place that a stated row shows, or that shows a quantity")
			case was != 'n' && was != kindOf(s.To.RawMessage[0]):
				refuse("/to", "no value of the type that the capture has there")
			}
		}
		if !found {
			nowhere = append(nowhere, i)
		}
	}
	return nowhere, err
}

// AlarmError is an alarm of a platform that sets a property that a capture cannot show.
type AlarmError struct {
	Name string
	Err  error
}

func (e *AlarmError) Error() string { return "the alarm " + e.Name + ": " + e.Err.Error() }
func (e *AlarmError) Unwrap() error { return e.Err }

// CheckPlatformSets holds each alarm of h to the capture rs as CheckAlarmSets does, the places that Expand binds being shown by
// rows. A refusal is an AlarmError.
func CheckPlatformSets(h *platform.Hardware, rs []Resource, bound map[string]StatedRow) error {
	body, shown := bodiesOf(rs), map[[2]string]bool{}
	for _, r := range bound {
		shown[[2]string{trimmed(r.Path), r.Pointer}] = true
	}
	for _, name := range slices.Sorted(maps.Keys(h.Alarms)) {
		_, err := CheckAlarmSets(h, h.Alarms[name], body, func(path, pointer string) bool {
			return shown[[2]string{trimmed(path), pointer}]
		})
		if err != nil {
			return &AlarmError{name, err}
		}
	}
	return nil
}

// Unshown are the places that the alarms of h set and that no resource of rs has, by where the hardware file has each, sorted.
func Unshown(h *platform.Hardware, rs []Resource) []string {
	var out []string
	body := bodiesOf(rs)
	for name, a := range h.Alarms {
		nowhere, _ := CheckAlarmSets(h, a, body, func(string, string) bool { return false })
		for _, i := range nowhere {
			out = append(out, fmt.Sprintf("/alarms/%s/set/%d/at", name, i))
		}
	}
	slices.Sort(out)
	return out
}

// Unseen is what a check says of a place of Unshown that no capture of the tree has.
const Unseen = ": a place that no capture of the tree has, so the alarm never shows it"

// bodiesOf finds the body of rs at a path, with a slash at its end or without, as a service answers both.
func bodiesOf(rs []Resource) func(path string) ([]byte, bool) {
	bodies := map[string][]byte{}
	for _, r := range rs {
		bodies[trimmed(r.Path)] = r.Body
	}
	return func(path string) ([]byte, bool) {
		b, held := bodies[trimmed(path)]
		return b, held
	}
}

func trimmed(path string) string { return strings.TrimSuffix(path, "/") }

// kindOf is the type of the JSON value that starts with b, 'n' for null.
func kindOf(b byte) byte {
	switch b {
	case 't', 'f':
		return 'b'
	case '"', '{', '[', 'n':
		return b
	}
	return '0'
}
