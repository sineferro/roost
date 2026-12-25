// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

const placementFile = "placement.yaml"

// Placement is what a machine shows of where it stands and not of what it is: its slot, its tray's index, its rack. Each is a
// place by a name that a start gives a value for.
type Placement struct {
	Header  `yaml:",inline"`
	Entries map[string]Place `yaml:"entries"`
}

// Place is one of them: what values it takes, and every place of the controllers' trees that shows it, as `<path>#<pointer>`.
type Place struct {
	Type PlaceType `yaml:"type"`
	// Min and Max are the least and the greatest integer, or the fewest and the most characters of a string.
	Min int64    `yaml:"min"`
	Max int64    `yaml:"max"`
	At  []string `yaml:"at"`
}

// PlaceType is what JSON holds at a place.
type PlaceType string

// The types of a place.
const (
	PlaceInteger PlaceType = "integer"
	PlaceString  PlaceType = "string"
)

var placeTypes = []PlaceType{PlaceInteger, PlaceString}

// The bounds on a tree's places, on the pointers of one, and on the characters of a string.
const (
	maxPlaces     = 16
	maxPlaceAt    = 64
	maxPlaceChars = 256
)

// Value is the JSON of the value that text gives the place: an integer in range as JSON writes it, or a string of printable
// ASCII of a length in range, with no comma, which parts one place from the next where a start gives several. It is not ok
// for any other.
func (p Place) Value(text string) (value []byte, ok bool) {
	if p.Type == PlaceInteger {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < p.Min || n > p.Max || strconv.FormatInt(n, 10) != text {
			return nil, false
		}
		return []byte(text), true
	}
	refused := func(r rune) bool { return r < ' ' || r > '~' || r == ',' }
	if n := int64(len(text)); n < p.Min || n > p.Max || strings.ContainsFunc(text, refused) {
		return nil, false
	}
	value, err := json.Marshal(text)
	return value, err == nil
}

func checkPlacement(c *Placement) error {
	seen := map[string]bool{}
	return refusedBy(placementFile, cmp.Or(refuse(len(c.Entries) > maxPlaces, "/entries", "more than 16 places"),
		fault.Values("entries", c.Entries, func(k string, p Place) error {
			text := p.Type == PlaceString
			return cmp.Or(refuse(!IsName(k), "", "a place whose id is no name"), word("/type", p.Type, placeTypes),
				refuse(p.Max < p.Min, "/max", "below min"), refuse(text && p.Min < 1, "/min", "under one character"),
				refuse(text && p.Max > maxPlaceChars, "/max", "over 256 characters"),
				refuse(len(p.At) == 0 || len(p.At) > maxPlaceAt, "/at",
					"a place that is shown nowhere, or at more than 64 places"),
				fault.Each("at", p.At, func(at string) error {
					path, pointer := PlaceOf(&at)
					key := strings.TrimSuffix(path, "/") + "#" + pointer
					twice := seen[key]
					seen[key] = true
					return cmp.Or(refuse(!isPlace(at), "", errNoPlace.Error()),
						refuse(strings.Contains(pointer, "/@odata."), "", "an annotation"), refuse(twice, "", repeated))
				}))
		})))
}
