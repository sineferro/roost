// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/sineferro/roost/platform/binding"
)

// Why a stated row is refused, in words that follow the row's, beside binding.ErrRow and binding.ErrTooLarge. ErrQuantity,
// ErrReported and ErrWord are of rows that bind their places, which a node refuses as it takes its machine's state from
// them; every other one is Expand's. Each error wraps one of these and names a row by its index, never its text, or names
// the rows together where they pass a bound only together.
var (
	ErrUnplaced = errors.New("matches no captured place")
	ErrConflict = errors.New("binds a place another stated row binds")
	ErrQuantity = errors.New("names a quantity apart from its places")
	ErrReported = errors.New("binds a firmware slot at a place another controller answers")
	ErrWord     = errors.New("holds a captured word the machine has no word for")
)

// The bounds stated rows pass only together, each binding.ErrTooLarge too: the rows, the paths and pointers tried against
// them, and the places they bind.
var (
	ErrManyRows   = errors.New("the stated rows are more than the bound")
	ErrManyTries  = errors.New("the stated rows are tried at more paths and pointers than the bound")
	ErrManyPlaces = errors.New("the stated rows bind more places than the bound")
)

// rowsOver is the stated rows over a bound they pass only together.
type rowsOver struct{ bound error }

func (r rowsOver) Error() string { return "quantity: " + r.bound.Error() }

func (r rowsOver) Unwrap() []error { return []error{r.bound, binding.ErrTooLarge} }

// RowError is a stated row refused, by its index among the rows expanded.
type RowError struct {
	Index int
	Err   error
}

func (e *RowError) Error() string { return fmt.Sprintf("quantity: stated row %d %v", e.Index, e.Err) }

func (e *RowError) Unwrap() error { return e.Err }

func refused(i int, err error) error { return &RowError{i, err} }

// StatedError is a stated row of a platform's set refused: the set by its id, and the row by its index among the set's.
type StatedError struct {
	Set string
	Row int
	Err error
}

func (e *StatedError) Error() string {
	return fmt.Sprintf("quantity: stated row %d of %s %v", e.Row, e.Set, e.Err)
}

func (e *StatedError) Unwrap() error { return e.Err }

// Words are the words of a refusal of stated rows: the row of a set and how it is refused, a row of no set, rows over a
// bound only together or a limit that they do not show, and none for a cause of no row.
func Words(err error) string {
	if a, ok := errors.AsType[*AlarmError](err); ok {
		return a.Error()
	}
	why := wordsOf(err, binding.ErrRow, ErrUnplaced, ErrConflict, ErrQuantity, ErrReported, binding.ErrTooLarge, ErrWord,
		ErrLimitNumber, ErrLimitOrder, ErrLimitHealth, ErrLimitless)
	over := wordsOf(err, ErrManyRows, ErrManyTries, ErrManyPlaces, ErrLimitUnseen)
	at, ok := errors.AsType[*StatedError](err)
	switch {
	case ok:
		return fmt.Sprintf("row %d of controllers/%s.yaml %s", at.Row, at.Set, cmp.Or(why, "is refused"))
	case over != "":
		return over
	case errors.Is(err, binding.ErrTooLarge):
		return "the stated rows are over a bound they are read within"
	case why != "":
		return "a row " + why
	}
	return ""
}

func wordsOf(err error, among ...error) string {
	if i := slices.IndexFunc(among, func(e error) bool { return errors.Is(err, e) }); i >= 0 {
		return among[i].Error()
	}
	return ""
}
