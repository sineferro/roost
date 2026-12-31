// SPDX-License-Identifier: BSD-3-Clause

package admission

import (
	"cmp"
	"errors"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/start/importer"
)

// readErrors are the sentinels whose own words may follow a refusal's: the errors of what was read, never the bytes of it.
var readErrors = []error{
	platform.ErrMissing, platform.ErrRead, platform.ErrTooLarge, platform.ErrVersion, platform.ErrMalformed,
	platform.ErrReference, platform.ErrTemplates, platform.ErrTwoSources, platform.ErrChain, platform.ErrKey,
	roostdir.ErrLayout, roostdir.ErrTooMany, roostdir.ErrBytes, roostdir.ErrNoSuchBundle, machinefile.ErrInvalid,
	roostdir.ErrNoFamily,
	roostdir.ErrNoTree, profile.ErrClash, profile.ErrBaseline, profile.ErrDecoded, profile.ErrInvalid, profile.ErrTooMany,
	profile.ErrStray, importer.ErrUnsanitized, importer.ErrVersion, importer.ErrLimit, importer.ErrMalformed,
	importer.ErrAbsent, importer.ErrDefect, importer.ErrPart,
}

// Describe is "<where> is refused: <words>", with ": <reason>" where the cause has one: an import's refusal, whose cause
// and place are fixed words, bundles that differ, what finer, which may be nil, makes of the refusal, for the causes only
// its caller knows, or the words of what could not be read. Where falls back to the refusal's own, and the words stand
// alone for none.
func (r *Refusal) Describe(where string, finer func(error) string) string {
	if r.Where != "" {
		where = r.Where
	}
	text := r.Error()
	if where != "" {
		text = where + " is refused: " + text
	}
	why := ""
	if e, ok := errors.AsType[*importer.Refusal](r); ok {
		why = e.Error()
	}
	if e, ok := errors.AsType[*UsersError](r); ok {
		why = cmp.Or(why, e.Error())
	}
	if why == "" && finer != nil {
		why = finer(r)
	}
	if why = cmp.Or(why, Unread(r)); why == "" {
		return text
	}
	return text + ": " + why
}

// Unread is the words of what of a roost or a capture could not be read, "" where err is no such error.
func Unread(err error) string {
	for _, e := range readErrors {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return ""
}
