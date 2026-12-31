// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/start/quantity"
)

// A property that an alarm sets has the type of the captured value, at a place that nothing else shows, and one that the capture
// has nowhere is told of.
func TestCheckAlarmSets(t *testing.T) {
	const gpu = "/redfish/v1/Systems/1/Processors/GPU"
	bodies := map[string]string{gpu + "1": `{"Text":"a","On":true,"N":1,"Null":null,"Shown":2,"Obj":{}}`}
	for _, c := range []struct {
		set, why string
		nowhere  []int
	}{
		{`[{at: "` + gpu + `{i}#/Text", to: hot}, {at: "` + gpu + `{i}#/On", to: false}, {at: "` + gpu + `1#/N", to: -2.5}]`,
			"", nil},
		{`[{at: "` + gpu + `{i}#/Text", to: hot}, {at: "` + gpu + `{i}#/None", to: hot}, {at: "/none#/Text", to: hot}]`, "",
			[]int{1, 2}},
		{`[{at: "` + gpu + `{i}#/Text", to: 1}]`, "/set/0/to", nil},
		{`[{at: "` + gpu + `{i}#/Text", to: a}, {at: "` + gpu + `{i}#/N", to: "1"}]`, "/set/1/to", nil},
		{`[{at: "` + gpu + `{i}#/Null", to: a}]`, "", nil},
		{`[{at: "` + gpu + `{i}#/Obj", to: a}]`, "/set/0/to", nil},
		{`[{at: "` + gpu + `{i}#/Shown", to: 3}]`, "/set/0/at", nil},
	} {
		h := &platform.Hardware{}
		if err := yaml.Unmarshal([]byte(`
components: {gpu1: {kind: gpu}, gpu2: {kind: gpu}}
alarms: {out: {when: {key: "f:gpu{i}.absent"}, set: `+c.set+`}}`), h); err != nil {
			t.Fatal(err)
		}
		nowhere, err := quantity.CheckAlarmSets(h, h.Alarms["out"], func(path string) ([]byte, bool) {
			b, held := bodies[path]
			return []byte(b), held
		}, func(path, pointer string) bool { return path == gpu+"1" && pointer == "/Shown" })
		if (err == nil) != (c.why == "") || err != nil && !strings.Contains(err.Error(), c.why) || !slices.Equal(nowhere,
			c.nowhere) {
			t.Errorf("%s: %v, %v; want a refusal at %q, and %v nowhere", c.set, nowhere, err, c.why, c.nowhere)
		}
	}
}

// A service answers a path with a slash at its end as without, so both name one place, whichever the capture and the row have.
func TestPlacesOfEitherSpelling(t *testing.T) {
	for _, c := range []struct{ captured, at, to, refused, unshown string }{
		{"/a", "/a/#/X", "b", "", ""}, {"/a/", "/a#/X", "b", "", ""}, {"/a", "/a/#/X", "1", "/set/0/to", ""},
		{"/a/", "/a#/Row", "b", "/set/0/at", ""}, {"/a", "/a/#/Y", "b", "", "/alarms/out/set/0/at"},
		{"/a", "/b#/X", "b", "", "/alarms/out/set/0/at"},
	} {
		h := &platform.Hardware{}
		if err := yaml.Unmarshal([]byte("components: {gpu1: {kind: gpu}}\nalarms: {out: {when: {key: f:gpu1.absent}, set: [{at: "+
			c.at+", to: "+c.to+"}]}}"), h); err != nil {
			t.Fatal(err)
		}
		rs := []quantity.Resource{{Path: c.captured, Body: []byte(`{"X":"x","Row":"r"}`)}}
		err := quantity.CheckPlatformSets(h, rs, map[string]quantity.StatedRow{"": {Row: quantity.Row{Path: c.captured,
			Pointer: "/Row"}}})
		if (err == nil) != (c.refused == "") || err != nil && !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s set over %s: %v, want a refusal at %q", c.at, c.captured, err, c.refused)
		}
		if got := strings.Join(quantity.Unshown(h, rs), " "); got != c.unshown {
			t.Errorf("%s set over %s: unshown %q, want %q", c.at, c.captured, got, c.unshown)
		}
	}
}
