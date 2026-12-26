// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"io"
	"time"

	"github.com/sineferro/roost/program/exit"
)

// Settings are what a run is told, every path empty for none. A refusal names a setting as the commands' flags do.
type Settings struct {
	// Key is a file of 32 random bytes, private to its owner, outside any git work tree. Without one the run draws a key
	// and throws it away, so no later run matches its pseudonyms.
	Key string
	// Rules name the rule files past base, each embedded in the binary or in the roost's sanitizer directory.
	Rules []string
	// Denylist and Waivers are a file of words to report and one of findings to pass.
	Denylist, Waivers string
	// Roost holds the rule files, and is where the output goes when Out names none: it is staged under captures/raw and,
	// clean, moved with its report to captures/sanitized under the input's name.
	Roost string
	// Out is a run's output, a new path, in its input's form.
	Out string
	// Report is the report's file; none is <output name>.sanitize-report.json beside the output.
	Report string
	// Tools say that a run's input is a directory of what tools printed on a machine's own operating system, and name the
	// tool of each file: lspci, lspci-vvv, lshw.json, dmidecode or sys-devices. Without them an input is one when its files
	// have those names.
	Tools map[string]string
	// EmitMap is a new directory for the identity map, which holds the originals, and MapIn one an earlier run with the
	// same key wrote, whose originals join the sweep.
	EmitMap, MapIn string
	// Trace and Metrics are a recorded trace's directory and an exporter's metrics file, and TraceOut and MetricsOut the
	// new paths of their outputs. Each is given with its output.
	Trace, TraceOut, Metrics, MetricsOut string
	// KeepLogs keeps the log entries, swept in place, instead of dropping them.
	KeepLogs bool
	// ReplaceOUI replaces each MAC's OUI too.
	ReplaceOUI bool
	// DropETags drops the ETag of each body the run changed, which hashes the original values.
	DropETags bool
	// TimeShift, in whole seconds, is added to the times that tell when the input was taken, and to those that its
	// rules class as timestamps.
	TimeShift time.Duration
	// MaxInput is the most bytes a capture directory's files and bodies may total, and MaxBody the most of one body. Each
	// may raise its default, which zero is, and not lower it.
	MaxInput, MaxBody int64
	// Began, if set, is called once everything a run refuses before it reads its input's bodies is settled.
	Began func()
	// Name begins each line that the run writes to Stdout: where the report and an output left marked are, and which
	// originals the output keeps. No Stdout is no line.
	Name   string
	Stdout io.Writer
	// Stderr is where the run says, beginning with Name too, how much of each in-band file it did not understand.
	Stderr io.Writer
}

// settings are a run's settings with its limits checked, and its input.
type settings struct {
	Settings
	in  string
	lim limits
}

func checked(st Settings) (*settings, error) {
	lim, err := ceilings(st.MaxInput, st.MaxBody)
	if err != nil {
		return nil, err
	}
	if st.Key == "" && st.MapIn != "" {
		return nil, exit.Usagef("--map-in requires --key")
	}
	if st.TimeShift%time.Second != 0 {
		return nil, exit.Usagef("time-shift is not in whole seconds")
	}
	return &settings{Settings: st, lim: lim}, nil
}

// OwnKey is what a command logs of a run given no key.
const OwnKey = "sanitizing with a key of its own"
