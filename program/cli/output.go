// SPDX-License-Identifier: BSD-3-Clause

package cli

import (
	"io"

	"github.com/sineferro/roost/program/exit"
)

// Output is a command's standard output, which keeps the first write that failed: a reader of the output, a make
// target reading a digest or a file of JSON, must not take output cut short for a success.
type Output struct {
	w   io.Writer
	err error
}

// NewOutput is standard output w, none of it written.
func NewOutput(w io.Writer) *Output { return &Output{w: w} }

func (o *Output) Write(p []byte) (int, error) {
	if o.err != nil {
		return 0, o.err
	}
	n, err := o.w.Write(p)
	o.err = err
	return n, err
}

// Or is err, unless a write failed, which ends the command as an internal error.
func (o *Output) Or(err error) error {
	if o.err != nil {
		return &exit.Error{Kind: exit.Internal, Err: o.err}
	}
	return err
}
