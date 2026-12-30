// SPDX-License-Identifier: BSD-3-Clause

package binding_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/binding"
)

// written is what segments were read from.
func written(segs []binding.Segment) string {
	out := make([]string, len(segs))
	for i, s := range segs {
		switch {
		case s.Selector:
			out[i] = "{" + s.Hole + ":" + s.Prop + `="` + s.Value + `"}`
		case s.Hole != "":
			out[i] = s.Pre + "{" + s.Hole + "}" + s.Post
		default:
			out[i] = s.Pre
		}
	}
	return "/" + strings.Join(out, "/")
}

// Each bound takes what is at it and refuses what is one past it.
func TestBounds(t *testing.T) {
	const at, source = "/a#/", "q:"
	fill := func(start string, n int) string { return start + strings.Repeat("n", n-len(start)) }
	hole := func(n int) string { return "/a#/{" + strings.Repeat("h", n) + "}" }
	place := func(at string) error { _, err := binding.ParsePlace(at); return err }
	from := func(source string) error { _, err := binding.ParseSource(source, nil); return err }
	for name, c := range map[string]struct {
		parse    func(string) error
		at, past string
		want     error
	}{
		"a place's bytes":       {place, fill(at, binding.MaxText), fill(at, binding.MaxText+1), binding.ErrTooLarge},
		"a place's holes":       {place, at + strings.Repeat("{h}/", 8), at + strings.Repeat("{h}/", 9), binding.ErrTooLarge},
		"a hole's name's bytes": {place, hole(16), hole(17), binding.ErrRow},
		"a source's bytes":      {from, fill(source, binding.MaxText), fill(source, binding.MaxText+1), binding.ErrTooLarge},
	} {
		if err := c.parse(c.at); err != nil {
			t.Errorf("%s: %v at the bound, want it taken", name, err)
		}
		if err := c.parse(c.past); err != c.want {
			t.Errorf("%s: %v past the bound, want %v", name, err, c.want)
		}
	}
}

// A row that is taken loses nothing of what was written, and a source has the holes of its place alone.
func FuzzParse(f *testing.F) {
	f.Add("/redfish/v1/Systems/1#/PowerState", "host.power")
	f.Add(`/redfish/v1/Chassis/{c}/Thermal#/Temperatures/{i:Name="GPU/1"}/ReadingCelsius`, "q:gpu{c}.temp{i}")
	f.Add("/a/x{n}y#/b~1c", "c:{n}")
	f.Add("/a#/{b", "q:{c}")
	f.Fuzz(func(t *testing.T, at, source string) {
		place, err := binding.ParsePlace(at)
		if err != nil {
			return
		}
		if got := written(place.Path) + "#" + written(place.Pointer); got != at {
			t.Fatalf("%q is read as %q", at, got)
		}
		segs, err := binding.ParseSource(source, place.Holes())
		if err != nil {
			return
		}
		var got strings.Builder
		for _, s := range segs {
			got.WriteString(s.Pre)
			if s.Hole != "" {
				got.WriteString("{" + s.Hole + "}")
				if !strings.Contains(at, "{"+s.Hole) {
					t.Fatalf("the source %q has a hole that %q has not", source, at)
				}
			}
		}
		if got.String() != source {
			t.Fatalf("%q is read as %q", source, got.String())
		}
	})
}
