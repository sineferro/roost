// SPDX-License-Identifier: BSD-3-Clause

package seriesfile

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// valid checks what decoding cannot: that each capture is told from the others, and that rounds can be laid side by side.
func (s *Series) valid() error {
	if len(s.Captures) < 2 || !s.Captures[0].Rest() || !s.Captures[1].Rest() {
		return invalid("/captures", "it does not begin with two captures at rest, by which to tell what a BMC says by itself")
	}
	dirs, troubles := map[string]bool{}, map[string]*rounds{}
	last := Capture{}
	for i, c := range s.Captures {
		err := c.valid()
		if err == nil && dirs[c.Dir] {
			err = invalid("/dir", "a directory that is given twice")
		}
		if err == nil && !c.Rest() {
			if troubles[c.Trouble] == nil {
				troubles[c.Trouble] = &rounds{}
			}
			err = troubles[c.Trouble].take(c, last)
		}
		if err != nil {
			return fault.Under(err, "captures", i)
		}
		dirs[c.Dir], last = true, c
	}
	return nil
}

// rounds are those of a trouble so far. The first is the pattern of the others.
type rounds struct {
	first []Capture
	last  Capture
}

// take holds c, which comes after before in the file, to the rounds before it.
func (r *rounds) take(c, before Capture) error {
	on := r.last.Dir != "" && r.last == before && c.Round == r.last.Round
	switch {
	case on && c.Step != r.last.Step+1:
		return invalid("/step", "not the one after the step before it")
	case !on && c.Round != r.last.Round+1:
		return invalid("/round", "not the one after the round before it, or something came between the steps of one")
	case !on && c.Step != 1:
		return invalid("/step", "a round that does not begin with step 1")
	case !on && r.last.Step < len(r.first):
		return invalid("/round", "the round before it has fewer steps than the first")
	}
	if c.Round == 1 {
		r.first = append(r.first, c)
	}
	switch p := r.first[0]; {
	case c.Step > len(r.first):
		return invalid("/step", "a round with more steps than the first")
	case c.Fault != p.Fault:
		return invalid("/fault", "another fault than in the first step of this trouble")
	case c.Of != p.Of:
		return invalid("/of", "another part than in the first step of this trouble")
	case c.Signal != p.Signal:
		return invalid("/signal", "another signal than in the first step of this trouble")
	}
	r.last = c
	return nil
}

func (c Capture) valid() error {
	if !naming.Valid(c.Dir) {
		return invalid("/dir", "not the name of a directory beside the file")
	}
	if c.Rest() {
		if (c != Capture{Dir: c.Dir}) {
			return invalid("/trouble", "nothing is named that was done, though more is said of it")
		}
		return nil
	}
	if !word.MatchString(c.Trouble) {
		return invalid("/trouble", "not lower-case letters, digits and hyphens, at most 64")
	}
	for _, t := range [][2]string{{"/fault", c.Fault}, {"/of", c.Of}, {"/act", c.Act}, {"/signal", c.Signal}} {
		if len(t[1]) > maxText || strings.ContainsFunc(t[1], unicode.IsControl) {
			return invalid(t[0], "over 256 bytes, or with a control character")
		}
	}
	if c.Value == "" {
		return nil
	}
	if c.Signal == "" {
		return invalid("/signal", "a value of no signal")
	}
	if v, err := strconv.ParseFloat(c.Value, 64); err != nil || len(c.Value) > maxText || math.IsInf(v, 0) || math.IsNaN(v) {
		return invalid("/value", "not a number")
	}
	return nil
}
