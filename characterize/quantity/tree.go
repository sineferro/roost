// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/characterize/importer"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
)

// Of are the answers given as a table and stated rows read them: all but those whose body strict JSON refuses.
func Of(answers iter.Seq[importer.Resource]) []Resource {
	var rs []Resource
	for r := range answers {
		if r.Defect == "" {
			rs = append(rs, Resource{Path: r.Path, Body: r.Body, Controller: string(cmp.Or(r.Controller, answerer.BMC))})
		}
	}
	return rs
}

// Rows are the stated rows a platform tree binds a capture by: those of the sets it selects, in the order of their
// controllers, then those derived for its systems' boot progress.
type Rows struct {
	All []platform.StatedRow
	// Skipped are the sets whose rows are left out, by the dark controller they are of.
	Skipped map[string]*platform.Set
	sets    []string // the set each row is of, by its index; a derived row is of none
}

// RowsOf are the rows of pl over rs, a capture that holds no answer of the controllers dark, whose rows it cannot bind. A
// dark controller whose rows name a resource the capture holds is not dark but told apart from no other, and its rows
// stay, to be refused.
func RowsOf(rs []Resource, pl *platform.Platform, dark []string) Rows {
	held := map[string]bool{}
	for _, r := range rs {
		held[r.Path] = true
	}
	heldBy := func(rows []platform.StatedRow) bool {
		return slices.ContainsFunc(rows, func(r platform.StatedRow) bool {
			path, _, _ := strings.Cut(r.At, "#")
			return held[path]
		})
	}
	out := Rows{Skipped: map[string]*platform.Set{}}
	for _, id := range slices.Sorted(maps.Keys(pl.Sets)) {
		set := pl.Sets[id]
		if slices.Contains(dark, id) && len(set.Stated) > 0 && !heldBy(set.Stated) {
			out.Skipped[id] = set
			continue
		}
		out.All = append(out.All, set.Stated...)
		out.sets = append(out.sets, slices.Repeat([]string{set.ID}, len(set.Stated))...)
	}
	out.All = append(out.All, progressRows(rs, pl, out.All)...)
	return out
}

// Refused is err as the error of the set whose row it names, where it names one.
func (r Rows) Refused(err error) error {
	at, ok := errors.AsType[*RowError](err)
	if !ok {
		return err
	}
	if at.Index >= len(r.sets) {
		return fmt.Errorf("quantity: the row derived for a system's boot progress %w", at.Err)
	}
	return &StatedError{Set: r.sets[at.Index], Row: at.Index - slices.Index(r.sets, r.sets[at.Index]), Err: at.Err}
}
