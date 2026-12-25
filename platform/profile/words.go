// SPDX-License-Identifier: BSD-3-Clause

package profile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The names a family file gives each enumeration's values.
var (
	fromNames     = map[From]string{Capture: "capture", Manual: "manual", Emulated: "emulated", Provisional: "provisional"}
	formNames     = map[Form]string{Page: "page", Empty: "empty", Redfish: "redfish"}
	envelopeNames = map[Envelope]string{Wrapped: "wrapped", Direct: "direct"}
	matchNames    = map[Match]string{ByMessageID: "message-id", ByStatus: "status"}
	supportNames  = map[Support]string{Refused: "refused", Served: "served", Ignored: "ignored"}
	surfaceNames  = map[Surface]string{SensorReading: "sensor-reading", Legacy: "legacy", Listed: "listed", Report: "report"}
	numberNames   = map[Number]string{AsCaptured: "as-captured", Shortest: "shortest", IntString: "int-string"}
	spellingNames = map[Spelling]string{KeptSpelling: "as-captured", Words: "words", Digits: "digits"}
	unreadNames   = map[Unread]string{Null: "null", Omitted: "omitted", Last: "last"}
	listingNames  = map[Listing]string{Kept: "kept", Dropped: "dropped", Unlisted: "unlisted"}
	repeatNames   = map[Repeat]string{AsHeader: "header"}
)

// named sets v to the value names gives text, refusing a name it does not give.
func named[T comparable](names map[T]string, text []byte, v *T) error {
	for k, s := range names {
		if s == string(text) {
			*v = k
			return nil
		}
	}
	return fmt.Errorf("none of %s", strings.Join(slices.Sorted(maps.Values(names)), ", "))
}

// UnmarshalText reads a From by its name in a family file, refusing a name not given.
func (f *From) UnmarshalText(text []byte) error { return named(fromNames, text, f) }

// UnmarshalText reads a Form by its name in a family file.
func (f *Form) UnmarshalText(text []byte) error { return named(formNames, text, f) }

// UnmarshalText reads an Envelope by its name in a family file.
func (e *Envelope) UnmarshalText(text []byte) error { return named(envelopeNames, text, e) }

// UnmarshalText reads a Match by its name in a family file.
func (m *Match) UnmarshalText(text []byte) error { return named(matchNames, text, m) }

// UnmarshalText reads a Support by its name in a family file.
func (s *Support) UnmarshalText(text []byte) error { return named(supportNames, text, s) }

// UnmarshalText reads a Surface by its name in a family file.
func (s *Surface) UnmarshalText(text []byte) error { return named(surfaceNames, text, s) }

// UnmarshalText reads a Number by its name in a family file.
func (n *Number) UnmarshalText(text []byte) error { return named(numberNames, text, n) }

// UnmarshalText reads a Spelling by its name in a family file.
func (s *Spelling) UnmarshalText(text []byte) error { return named(spellingNames, text, s) }

// UnmarshalText reads an Unread by its name in a family file.
func (u *Unread) UnmarshalText(text []byte) error { return named(unreadNames, text, u) }

// UnmarshalText reads a Listing by its name in a family file.
func (l *Listing) UnmarshalText(text []byte) error { return named(listingNames, text, l) }

// UnmarshalText reads a Repeat by its name in a family file.
func (r *Repeat) UnmarshalText(text []byte) error { return named(repeatNames, text, r) }
