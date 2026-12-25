// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"context"
	"path/filepath"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/program/exit"
)

// Plan is a run settled before its input exists.
type Plan struct {
	s    *settings
	opts *options
}

// Prepare makes every check of the settings that needs no input, so a command can refuse before it does anything
// else, and makes nothing.
func Prepare(st Settings) (*Plan, error) {
	s, err := checked(st)
	if err != nil {
		return nil, err
	}
	o, err := readOptions(s)
	if err != nil {
		return nil, err
	}
	if err := checkWhere(s); err != nil {
		return nil, err
	}
	return &Plan{s: s, opts: o}, nil
}

// checkWhere refuses an output that cannot go where the settings say: an --out that is there or that git would not
// ignore, or no --out and no roost that takes a sanitized output.
func checkWhere(s *settings) error {
	if s.Out != "" {
		out, err := resolve(s.Out)
		if err != nil {
			return exit.Usagef("--out is not usable")
		}
		if exists(out) {
			return exit.Usagef("--out exists")
		}
		return atrest.CheckIgnored(out)
	}
	root, err := roostDir(s.Roost)
	if err != nil {
		return err
	}
	return atrest.CheckIgnored(filepath.Join(root, filepath.FromSlash(roostdir.SanitizedDir), "unit"))
}

// Run is the run on the capture directory in, which the caller holds when held is set, so the run takes no lock of its
// own.
func (p *Plan) Run(ctx context.Context, in string, held bool) error {
	r := newRunner(ctx, p.s.Settings)
	r.held = held
	s := *p.s
	s.in = in
	return r.execute(func() error { return r.capture(&s, p.opts) })
}
