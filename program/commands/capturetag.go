// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"strings"

	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

// tagFlags are the capture tag command's, read from the command line alone.
var tagFlags = []config.Flag{
	{Name: "in", Help: "the capture directory, raw or sanitized, which must be complete; required"},
	{Name: "state", Help: "the states the capture shows, comma-separated, in place of any it records"},
	{Name: "unit", Help: "the opaque label of the unit the capture is of, in place of any it records"},
	{Name: "family", Help: "the family the capture is read as, in place of any it records"},
}

// tagCapture is the capture tag command, given the flags set, by name. Its error carries the exit code (exit.Code).
func tagCapture(set map[string]string) error {
	in, tags := set["in"], capture.Tags{Unit: set["unit"], Family: set["family"]}
	if set["state"] != "" {
		tags.States = strings.Split(set["state"], ",")
	}
	switch {
	case in == "":
		return exit.Usagef("--in is required")
	case tags.States == nil && tags.Unit == "" && tags.Family == "":
		return exit.Usagef("--state, --unit or --family is required")
	}
	return capture.Tag(in, tags)
}
