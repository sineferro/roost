// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"errors"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/start/admission"
	"github.com/sineferro/roost/start/quantity"
)

// Starter is why the start req of r would be refused, in the words that follow the place it names, nil where it would not
// be. A program that can model a node gives its own, so that nothing is proposed that its check then refuses.
type Starter func(r *roostdir.Roost, req admission.Request) error

// errResolve is a start that failed in no way a refusal says.
var errResolve = errors.New("the start could not be resolved")

// Bound is the Starter of a program with no node to model: the start resolves, so that the capture is one its tree admits,
// and each stated row of the tree binds its place over the capture, which shows no other number of a limit than the
// hardware, and has what its alarms set. What a machine makes of the values bound, it cannot say.
func Bound(r *roostdir.Roost, req admission.Request) error {
	res, err := admission.Resolve(r, req)
	if err == nil && res.Platform() != nil {
		rs := quantity.Of(res.Store().Lent())
		rows := quantity.RowsOf(rs, res.Platform(), res.Dark())
		bound, unbound := quantity.Expand(rs, rows.All)
		if err = unbound; err == nil {
			// A health that the rules do not give is a difference that a node tells of, and no start that it refuses.
			if err = quantity.CheckLimits(&res.Platform().Hardware, rows.All, bound); errors.Is(err, quantity.ErrLimitHealth) {
				err = nil
			}
		}
		if err == nil {
			err = quantity.CheckPlatformSets(&res.Platform().Hardware, rs, bound)
		}
		if err != nil {
			err = admission.Refuse(admission.KindModel, rows.Refused(err))
		}
	}
	var ref *admission.Refusal
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &ref):
		return errResolve
	}
	return errors.New(ref.Describe("", quantity.Words))
}

// starts is the request's Starter.
func (r Request) starts() Starter {
	if r.Starts == nil {
		return Bound
	}
	return r.Starts
}

// words is text with the commands of the request's program in it, roost's own where the request names none.
func (r Request) words(text string) string {
	if r.Program.Name == "" {
		r.Program = config.Program{Name: "roost", Roost: "roost"}
	}
	return r.Program.Words(text)
}
