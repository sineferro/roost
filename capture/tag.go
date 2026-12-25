// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"errors"

	"github.com/sineferro/roost/clock"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/dirlock"
	"github.com/sineferro/roost/program/exit"
)

// Tags are what a capture shows that only its operator knows, and the family it is read as; an empty one is not given.
type Tags struct {
	States       []string
	Unit, Family string
}

// Tag records tags in the complete capture directory dir, as a run given them records them; one not given leaves what the
// capture records. With no roost to look in, a family is held to the form of a family's name alone. Its error carries an
// exit code (exit.Code).
func Tag(dir string, tags Tags) error {
	switch {
	case !capdir.ValidStates(tags.States):
		return exit.Usagef("--state is at most 8 different ids, each of lower-case words joined by hyphens")
	case tags.Unit != "" && !capdir.ValidUnit(tags.Unit):
		return exit.Usagef("--unit is a lower-case label of at most 32 characters")
	case tags.Family != "" && !naming.Valid(tags.Family):
		return exit.Usagef("--family is a family's name: a letter or digit, then at most 127 letters, digits, dots, " +
			"underscores and hyphens")
	}
	lock, err := dirlock.Lock(clock.Real(), dir, true)
	if err != nil {
		return exit.Usagef("--in is no capture directory, or is locked by another run")
	}
	defer lock.Close()
	switch err := capdir.SetTags(dir, tags.States, tags.Unit, tags.Family); {
	case err == nil:
		return nil
	case errors.Is(err, capdir.ErrIncomplete):
		return exit.Usagef("the capture is not complete")
	case errors.Is(err, capdir.ErrUntaggable):
		return exit.Usagef("--in is no capture directory that can be tagged%s", marker.LaterWords(err))
	default:
		return &exit.Error{Kind: atrest.Kind(err), Err: errors.New("the tags could not be written")}
	}
}
