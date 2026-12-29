// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"fmt"
	"path"
	"slices"
)

// The kinds of storage a recipe gives.
const (
	StorageFlash = "flash"
	StorageEMMC  = "emmc"
)

// RecipeStorage is one drive: its kind, the emulator's index of it on its interface (the next free where left out, set once
// the file is checked; an eMMC from 2), its size, and the pieces of the image copied into it, the rest left blank.
type RecipeStorage struct {
	As     string        `yaml:"as"`
	Index  *int          `yaml:"index,omitempty"`
	Size   Size          `yaml:"size"`
	Pieces []RecipePiece `yaml:"pieces,omitempty"`
	Holds  *RecipeHolds  `yaml:"holds,omitempty"`
}

// RecipeHolds says that a flash is a part's own, and holds its firmware as an image of the Format: the host's flash, which
// the controller writes and the part reads. It is built to hold the version active in the machine, and is never built again.
type RecipeHolds struct {
	Component string `yaml:"component"`
	Firmware  string `yaml:"firmware"`
	Format    string `yaml:"format"`
}

// RecipePiece is a part of the image: Length bytes from From (all that follows From where 0), copied to At.
type RecipePiece struct {
	At     Size `yaml:"at"`
	From   Size `yaml:"from,omitempty"`
	Length Size `yaml:"length,omitempty"`
}

func (c emuCheck) storage(at string, r *Recipe) error {
	if len(r.Storage) == 0 || r.Storage[0].As != StorageFlash {
		return c.bad(at+"/storage", "no boot flash first")
	}
	type drive struct {
		as string
		n  int
	}
	var flashes Size
	// An eMMC is the third card of the board's SD controllers, as the emulator numbers them.
	taken, next := map[drive]bool{}, map[string]int{StorageEMMC: 2}
	held := map[RecipeHolds]bool{}
	for j, s := range r.Storage {
		sat := fmt.Sprintf("%s/storage/%d", at, j)
		if s.As != StorageFlash && s.As != StorageEMMC {
			return c.bad(sat+"/as", "a storage that is neither flash nor emmc")
		}
		largest := Size(maxFlash)
		if s.As == StorageEMMC {
			largest = maxEMMC
		}
		if s.Size <= 0 || s.Size > largest {
			return c.bad(sat+"/size", "a size that is not above 0 and within the bound")
		}
		if s.As == StorageFlash {
			flashes += s.Size
		}
		n, where := next[s.As], sat
		if s.Index != nil {
			n, where = *s.Index, sat+"/index"
		}
		if n < 0 || n > maxIndex || taken[drive{s.As, n}] {
			return c.bad(where, "an index past the interface's or in use")
		}
		taken[drive{s.As, n}], next[s.As] = true, n+1
		r.Storage[j].Index = &n
		if err := c.pieces(sat, s); err != nil {
			return err
		}
		if s.Holds != nil {
			if err := c.heldFlash(sat, j, s, held); err != nil {
				return err
			}
		}
	}
	if r.ESPI != nil && r.ESPI.Flash != nil {
		f, fat := r.ESPI.Flash, at+"/espi/flash"
		if f.Size <= 0 || f.Size > maxFlash {
			return c.bad(fat+"/size", "a size that is not above 0 and within the bound")
		}
		if err := c.partHeld(fat, f.Holds, held); err != nil {
			return err
		}
		flashes += f.Size
	}
	// What the pieces of an eMMC write is only known from the image, so the build counts that.
	if flashes > MaxWritten {
		return c.bad(at+"/storage", "flashes beyond the bound in all")
	}
	return nil
}

// heldFlash checks a drive that is a part's own: which drive may be one, and what it holds.
func (c emuCheck) heldFlash(at string, j int, s RecipeStorage, held map[RecipeHolds]bool) error {
	switch {
	case s.As != StorageFlash:
		return c.bad(at+"/holds", "a part's image on a storage that is no flash")
	case j == 0:
		return c.bad(at+"/holds", "a part's image on the boot flash, which is the controller's")
	case s.Index == nil:
		return c.bad(at+"/index", "a part's flash without the index of the board's drive it is")
	case len(s.Pieces) > 0:
		return c.bad(at+"/pieces", "pieces of the image in a part's flash")
	}
	return c.partHeld(at, *s.Holds, held)
}

// partHeld checks the part's firmware that the flash at holds, which no two flashes hold.
func (c emuCheck) partHeld(at string, h RecipeHolds, held map[RecipeHolds]bool) error {
	part, known := c.hw.Components[h.Component]
	slot := RecipeHolds{Component: h.Component, Firmware: h.Firmware}
	switch {
	case !known:
		return c.ref(at+"/holds/component", "a part the hardware does not have")
	case !slices.ContainsFunc(c.hw.Wiring[c.controller].Flash, func(p string) bool {
		ok, _ := path.Match(p, h.Component)
		return ok
	}):
		return c.ref(at+"/holds/component", "a part the controller does not flash")
	case !slices.Contains(part.Firmware, h.Firmware):
		return c.ref(at+"/holds/firmware", "firmware the part does not have")
	case !passName.MatchString(h.Format):
		return c.bad(at+"/holds/format", "a format's name outside the allowed form")
	case held[slot]:
		return c.bad(at+"/holds", "a firmware of a part that another flash holds")
	}
	held[slot] = true
	return nil
}

// pieces checks that each piece lies within its storage and that no two overlap. A piece of no length is judged by its
// start alone, as one byte.
func (c emuCheck) pieces(at string, s RecipeStorage) error {
	type span struct {
		from, to Size
		j        int
	}
	spans := make([]span, 0, len(s.Pieces))
	for j, p := range s.Pieces {
		pat := fmt.Sprintf("%s/pieces/%d", at, j)
		switch {
		case p.At < 0 || p.At >= s.Size:
			return c.bad(pat, "a piece that starts outside its storage")
		case p.Length < 0 || p.Length > s.Size-p.At:
			return c.bad(pat, "a piece that ends outside its storage")
		case p.From < 0 || p.From > maxEMMC-max(p.Length, 1):
			return c.bad(pat+"/from", "an offset outside any image the storage could take")
		}
		spans = append(spans, span{p.At, p.At + max(p.Length, 1), j})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	var reach span
	for k, sp := range spans {
		if k > 0 && sp.from < reach.to {
			return c.bad(fmt.Sprintf("%s/pieces/%d", at, max(sp.j, reach.j)), "pieces that overlap")
		}
		if k == 0 || sp.to > reach.to {
			reach = sp
		}
	}
	return nil
}
