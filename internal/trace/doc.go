// SPDX-License-Identifier: BSD-3-Clause

// Package trace reads and writes the recording proxy's trace format.
//
// A trace is a directory: the marker, trace.jsonl, and a file under bodies/ for each body stored. The first line of
// trace.jsonl is the Header. Then come records in the order they were written: a Line for each request, the client's role at
// most once, a Gap for lines lost, and a Stop, which is the last. Lines need not come in the order of their seq, and none
// has the seq of another. A trace with no Stop is of a run that died.
//
// Writer and Reader hold a trace to the same rules: the writer refuses a line that the reader would, and the reader takes a
// line only if it is, byte for byte, what the writer would write for it. Both are bounded, a line by MaxLine and a trace by
// Limits. A refusal wraps ErrMalformed or ErrOver and names the line and the rule, never the bytes. ErrPartial is a last line
// with no newline, which a run that was killed may leave: the lines before it are good.
//
// A Writer is safe for concurrent use. A write that fails is cut back, so the trace ends in a whole line, and where it
// cannot be cut back nothing more is written. Under Limit, a line past the limit is refused and a body is stored only up to
// it, and after either no line is taken but one whose bytes Hold held; room is kept for the role, the gaps and the stop
// that end the trace. Close waits for no write that the disk holds up.
//
// A body is stored beside its line, in a Sidecar as it streams or by Put whole, and the line gives its length, its SHA-256
// and how much of it was stored. ReadBody reads one that was stored whole, and holds it to both.
package trace
