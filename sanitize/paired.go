// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"

	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/program/exit"
)

type paired struct {
	t       *traceIn
	metrics []byte
}

func readPaired(ctx context.Context, s *settings) (*paired, error) {
	pr := &paired{}
	var err error
	if s.Trace != "" {
		if pr.t, err = readTraceIn(ctx, s.Trace, s.lim); err != nil {
			return nil, err
		}
	}
	if s.Metrics != "" {
		if pr.metrics, err = readMetricsIn(s.Metrics); err != nil {
			return nil, err
		}
	}
	return pr, nil
}

func (pr *paired) collect(c *collector, set *rules.Set, dropLogs bool) error {
	if pr.t != nil {
		if err := collectTrace(c, set, pr.t, dropLogs); errors.Is(err, errTraceChanged) {
			return err
		} else if err != nil {
			return exit.Usagef("the trace holds too many identifiers")
		}
		if err := secretsWin(c, pr.t); err != nil {
			return exit.Usagef("the trace holds too many identifiers")
		}
	}
	if pr.metrics != nil {
		var err error
		metricsPlaced(pr.metrics, func(s, label string, _, _ int) string { err = cmp.Or(err, c.label(label, s)); return s })
		if err != nil {
			return exit.Usagef("the metrics file holds too many identifiers")
		}
	}
	return nil
}

// write writes the paired outputs and scans them, returning the scan's result.
func (pr *paired) write(j *job, s *settings) (*scanResult, *written, error) {
	if j.texts == nil {
		j.texts = newPassing()
	}
	w := &written{types: map[string]int{}, tagged: map[string]bool{}, opaque: map[string]bool{}, pages: map[string]bool{},
		passed: j.texts}
	if pr.t != nil {
		dir, err := atrest.Open("", s.TraceOut, "sanitized", pr.t.header.Start)
		if err != nil {
			return nil, nil, err
		}
		j.undo = append(j.undo, removing(dir.Path))
		if err := writeTraceOut(j.plan, w, j.c, pr.t, dir.Path); err != nil {
			if errors.Is(err, errTraceChanged) || errors.Is(err, errTraceLimit) || errors.Is(err, errTraceSecrets) {
				return nil, nil, err
			}
			return nil, nil, refusal(exit.Internal, "the trace could not be written")
		}
	}
	if pr.metrics != nil {
		// The metrics output is one file, so its marker stands beside it, made first so it is never unmarked.
		mark := marker.Beside(s.MetricsOut)
		if err := marker.CreateAt(mark, marker.Sanitize, metricsFormat, j.clk.Now()); err != nil {
			return nil, nil, refusal(atrest.Kind(err), "the metrics output could not be made")
		}
		j.undo = append(j.undo, func() { os.Remove(mark) })
		f, err := os.OpenFile(s.MetricsOut, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, nil, refusal(atrest.Kind(err), "the metrics output could not be made")
		}
		j.undo = append(j.undo, func() { os.Remove(s.MetricsOut) })
		_, err = f.Write(sweepMetrics(j.plan, w, pr.metrics))
		if err := errors.Join(err, f.Close()); err != nil {
			return nil, nil, refusal(exit.Internal, "the metrics output could not be written")
		}
	}
	opts := j.scanOptions(w)
	opts.creds = j.plan.set
	sc, err := newScanner(opts)
	if err != nil {
		return nil, nil, err
	}
	var tr *traceIn
	if s.TraceOut != "" {
		if tr, err = readTraceOut(j.ctx, s.TraceOut); err != nil {
			return nil, nil, j.scanFailed(err)
		}
	}
	if err := scanPaired(sc, tr, s.MetricsOut); err != nil {
		return nil, nil, j.scanFailed(err)
	}
	res, err := sc.done()
	return res, w, j.scanFailed(err)
}

// writePaired writes the paired outputs, with the output's own, and joins what they hold to its scan and counts.
func (j *job) writePaired(pr *paired, s *settings) error {
	if pr.t == nil && pr.metrics == nil {
		return nil
	}
	res, w, err := pr.write(j, s)
	if err != nil {
		return err
	}
	j.scanned.findings = append(j.scanned.findings, res.findings...)
	j.scanned.review = append(j.scanned.review, res.review...)
	j.scanned.listed = j.scanned.listed || res.listed
	for i, u := range res.used {
		j.scanned.used[i] = j.scanned.used[i] || u
	}
	j.written.redacted += w.redacted
	j.written.errorPages += w.errorPages
	for _, u := range w.drops {
		if !slices.Contains(j.written.drops, u) {
			j.written.drops = append(j.written.drops, u)
		}
	}
	for _, u := range w.etags {
		j.written.untagged(u, true)
	}
	for _, o := range []string{s.TraceOut, s.MetricsOut} {
		if o != "" {
			j.also = append(j.also, o)
		}
	}
	return nil
}

// metricsFormat is the format a metrics output's marker records: the exporter's text, which has no format of
// its own.
const metricsFormat = 0

// unmark takes the marker off the metrics output of a clean run, if it wrote one, and has the run put it back if it
// fails after.
func (pr *paired) unmark(r *runner, s *settings) error {
	if pr.metrics == nil {
		return nil
	}
	mark := marker.Beside(s.MetricsOut)
	line, err := os.ReadFile(mark)
	if err == nil {
		err = unmarkBeside(s.MetricsOut)
	}
	if err != nil {
		return refusal(exit.Internal, "the metrics output's marker could not be removed")
	}
	before := r.remark
	r.remark = func() {
		if before != nil {
			before()
		}
		if err := atrest.WriteFile(mark, line); err != nil {
			r.say("the metrics output could not be marked again")
		}
	}
	step("metrics unmarked", s.MetricsOut)
	return nil
}

// stamp stamps the trace output of a clean run, if it wrote one: last, so nothing a run may still fail at follows it.
func (pr *paired) stamp(out, report string, j *job) error {
	if pr.t == nil {
		return nil
	}
	if err := stampTrace(out, report, j.set); err != nil {
		return refusal(exit.Internal, "the trace output could not be stamped")
	}
	return nil
}
