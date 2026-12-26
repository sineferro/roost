// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/clock"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/dirlock"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
	"github.com/sineferro/roost/program/exit"
)

// runner is one sanitize run: what it made, which a run that does not finish takes away again.
type runner struct {
	name   string // what each line said on stdout or stderr begins with
	stdout io.Writer
	stderr io.Writer
	ctx    context.Context
	clk    clock.Clock
	held   bool     // the caller holds the input, so the run takes no lock of its own
	temp   []func() // working copies, removed whatever happens
	undo   []func() // the output and its report, removed when the run is refused or fails
	maps   []func() // the identity map, removed unless the run exits 0 or 1
	keep   bool     // the output stays, where it is, whatever fails after
	// remark puts back the marker a clean output lost, in staging, when the run fails after.
	remark func()
}

func each(fns []func()) {
	for _, f := range slices.Backward(fns) {
		f()
	}
}

func newRunner(ctx context.Context, st Settings) *runner {
	return &runner{name: st.Name, stdout: st.Stdout, stderr: st.Stderr, ctx: ctx, clk: runClock(clock.Real())}
}

// ErrNoInput is the refusal of a run on no input, and of a scan of none.
var ErrNoInput = exit.Usagef("no input is named")

// Run sanitizes the capture directory or directory of IPMI dumps or of in-band output in, and the trace and the metrics
// file st names with it, under one mapping. Every output is marked before it holds anything, and loses its marker only
// when the scan of them all finds nothing. The error's kind is exit.Findings when it found something: the outputs then
// stay, marked, with the report. Any other failure before the report takes away what the run made. So does ctx, once it
// is done, with a usage error that wraps its own; past the report the run ends as it would have.
func Run(ctx context.Context, in string, st Settings) error {
	r := newRunner(ctx, st)
	return r.execute(func() error {
		s, err := checked(st)
		if err != nil {
			return err
		}
		s.in = in
		return r.capture(s, nil)
	})
}

// RunPaired is Run for the trace and the metrics file st names alone; Out and DropETags are not read. A clean trace output
// is stamped and keeps its marker, for the verify of a trace to take off.
func RunPaired(ctx context.Context, st Settings) error {
	r := newRunner(ctx, st)
	return r.execute(func() error {
		s, err := checked(st)
		if err != nil {
			return err
		}
		return r.pairedOnly(s)
	})
}

// say writes one line of the run's.
func (r *runner) say(format string, args ...any) {
	if r.stdout != nil {
		fmt.Fprintf(r.stdout, "%s: %s\n", r.name, fmt.Sprintf(format, args...))
	}
}

// execute is the run body, and what a run that stops anywhere takes away again.
func (r *runner) execute(body func() error) (err error) {
	defer func() {
		// A panic says no more than that the run failed.
		if recover() != nil {
			err = refusal(exit.Internal, "internal error")
		}
		if err != nil && r.remark != nil {
			r.remark()
		}
		var e *exit.Error
		if err != nil && (!errors.As(err, &e) || e.Kind != exit.Findings) {
			if !r.keep {
				each(r.undo)
			}
			each(r.maps)
		}
		each(r.temp)
	}()
	err = body()
	// What a stop cuts short fails in words of its own. Past keep the output is whole, and the failure is no stop's.
	if err != nil && !r.keep {
		err = cmp.Or(stopped(r.ctx), err)
	}
	return err
}

// capture is the run on the input s names, stage by stage, with the options o a caller read already, if it did.
// Everything refused is refused before the output is made, and what a stage makes is registered on the runner at
// once, so a run that stops anywhere takes it away again.
func (r *runner) capture(s *settings, o *options) error {
	if s.in == "" {
		return ErrNoInput
	}
	in, err := readInput(s, o)
	if err != nil {
		return err
	}
	pl, err := placeOutputs(s, in)
	if err != nil {
		return err
	}
	pr, err := readPaired(r.ctx, s)
	if err != nil {
		return err
	}
	if pr.t != nil && pr.t.torn {
		r.say("the trace's last line is cut short: it is left out")
	}
	if in.form == formCapture && !r.held {
		// A capture run holds its directory exclusively, so a shared lock fails while one runs.
		lock, err := dirlock.Lock(r.clk, in.resolved, false)
		if err != nil {
			return exit.Usagef("the input is not usable or a capture holds it")
		}
		defer lock.Close()
	}
	mapDir, err := r.reserveMap(s)
	if err != nil {
		return err
	}
	if s.Began != nil {
		s.Began()
	}

	j, err := r.collect(s, in, pr)
	if err != nil {
		return err
	}
	m, err := r.makeOutput(s, in, pl)
	if err != nil {
		return err
	}
	if err := j.write(m.out); err != nil {
		return err
	}
	if err := j.writePaired(pr, s); err != nil {
		return err
	}
	open, err := j.report(m.out, m.report)
	if err != nil {
		return err
	}
	step("reported", m.report)
	// The last point a stop can take everything away: past it the marker comes off and the output moves.
	if err := stopped(r.ctx); err != nil {
		return err
	}
	// From here the output and its report stay, marked, whatever fails.
	r.keep = true
	r.tell(j.lost)
	if mapDir != "" {
		if err := writeMap(mapDir, in.key, j.c.list, j.plan, r.clk.Now()); err != nil {
			j.summary(m.report)
			// The output is whole by now, so this is no refusal of the run: the output stays, marked.
			if !pl.explicit {
				r.say("output left in staging at %s", m.out)
			}
			return refusal(exit.Internal, "the identity map could not be written")
		}
	}
	err = r.deliver(pl, m, open)
	if err == nil && open == 0 {
		// A clean output's report moved with it, unless the stamp fails and both go back.
		at := cmp.Or(pl.repDest, m.report)
		if err = pr.unmark(r, s); err == nil {
			err = pr.stamp(s.TraceOut, at, j)
		}
		if err == nil {
			j.summary(at)
			r.remark = nil
			return nil
		}
	}
	j.summary(m.report)
	if err != nil {
		return err
	}
	return refusal(exit.Findings, fmt.Sprintf("%d residual findings: see the report", open))
}

// pairedOnly is the run of the paired inputs alone: the stages of a run with an input, less the input's and its
// output's. Where a stage differs from that run's, it keeps its own words and order.
func (r *runner) pairedOnly(s *settings) error {
	if s.Trace == "" && s.Metrics == "" {
		return exit.Usagef("--trace or --metrics is required")
	}
	o, err := readOptions(s)
	if err != nil {
		return err
	}
	carried, err := readCarried(s, o.key)
	if err != nil {
		return err
	}
	repR, err := placePaired(s)
	if err != nil {
		return err
	}
	pr, err := readPaired(r.ctx, s)
	if err != nil {
		return err
	}
	if pr.t != nil && pr.t.torn {
		r.say("the trace's last line is cut short: it is left out")
	}
	mapDir, err := r.reserveMap(s)
	if err != nil {
		return err
	}
	if s.Began != nil {
		s.Began()
	}
	j, err := r.collectPaired(s, o, carried, pr)
	if err != nil {
		return err
	}
	if err := reserve(repR); err != nil {
		return err
	}
	r.undo = append(r.undo, func() { os.Remove(repR) })
	res, w, err := pr.write(j, s)
	if err != nil {
		return err
	}
	j.scanned, j.written = res, w
	out := ""
	if s.TraceOut == "" {
		out, j.fileOut = s.MetricsOut, true
	} else {
		j.also = slices.DeleteFunc([]string{s.TraceOut, s.MetricsOut}, func(o string) bool { return o == "" })
	}
	open, err := j.report(out, repR)
	if err != nil {
		return err
	}
	step("reported", repR)
	if err := stopped(r.ctx); err != nil {
		return err
	}
	r.keep = true
	j.summary(repR)
	if mapDir != "" {
		if err := writeMap(mapDir, o.key, j.c.list, j.plan, r.clk.Now()); err != nil {
			return refusal(exit.Internal, "the identity map could not be written")
		}
	}
	if open > 0 {
		return refusal(exit.Findings, strconv.Itoa(open)+" residual findings: see the report")
	}
	if err := pr.unmark(r, s); err != nil {
		return err
	}
	if err := pr.stamp(s.TraceOut, repR, j); err != nil {
		return err
	}
	r.remark = nil
	return nil
}

// stopped is the refusal of a run whose context is done, an error that wraps the context's own.
func stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return exit.Usagef("the run was stopped: %w", err)
	}
	return nil
}

// collect reads the input, collects its originals and the paired inputs', and draws the pseudonyms.
func (r *runner) collect(s *settings, in *input, pr *paired) (*job, error) {
	vocab, err := rules.Shipped()
	if err != nil {
		return nil, refusal(exit.Internal, "the vocabulary could not be read")
	}
	c := newCollector(in.set, vocab)
	c.times = newMoments(s.TimeShift)
	if err := c.carry(in.carried); errors.Is(err, errTooMany) {
		return nil, exit.Usagef("the identity map holds too many identifiers")
	} else if err != nil {
		return nil, exit.Usagef("the identity map holds a line no collection makes")
	}
	j := &job{runner: r, set: in.set, deny: in.deny, waivers: in.waivers, key: in.key, opts: s.draw(in.carried), c: c,
		form: in.form, in: s.in, inR: in.resolved, keepLogs: s.KeepLogs, dropETags: s.DropETags, lim: s.lim}
	if in.form == formIPMI {
		files, ignored, err := readIPMI(in.resolved)
		if err != nil {
			return nil, exit.Usagef("the input holds a dump that cannot be read")
		}
		if err := c.ipmi(files); err != nil {
			return nil, exit.Usagef("the input holds too many identifiers")
		}
		j.ipmi, j.ignored = files, ignored
	} else if in.form == formInband {
		files, ignored, err := readInband(in.resolved, s.Tools)
		if errors.Is(err, errInput) {
			return nil, exit.Usagef("the input cannot be read")
		}
		if err != nil {
			return nil, err
		}
		if err := c.inband(r.ctx, files); err != nil {
			return nil, err
		}
		j.inband, j.ignored = files, ignored
	} else if err := j.read(); err != nil {
		return nil, err
	}
	if err := pr.collect(c, in.set, !s.KeepLogs); err != nil {
		return nil, err
	}
	if err := j.draw(); err != nil {
		return nil, err
	}
	if !sameDraw(in.carried, c.carriedAt, c.list, j.plan) {
		return nil, exit.Usagef("the identity map's pseudonyms are not this run's: another option, rule set or map")
	}
	// A state or a unit rewritten would no longer be the one a roost tags the capture with.
	if j.d != nil {
		kept := func(s string) bool { return j.plan.field(nil, "", nil, s, false) == s }
		c := j.d.Capture
		if slices.ContainsFunc(c.States, func(st string) bool { return !kept(st) }) {
			return nil, exit.Usagef("the capture records a state that holds a value of the capture: tag it with another state")
		}
		if !kept(c.Unit) {
			return nil, exit.Usagef("the capture records a unit that holds a value of the capture: tag it with another unit")
		}
	}
	return j, nil
}

// draw is how a run draws its pseudonyms: a serial or session pseudonym the residual scan would report is drawn
// again, and the pseudonyms of the carried lines of an identity map are held.
func (s *settings) draw(carried []mapLine) identity.Options {
	held := map[string]string{}
	for _, l := range carried {
		if l.Class == string(identity.Serial) {
			held[l.Original] = l.Pseudonym
		}
	}
	return identity.Options{ReplaceOUI: s.ReplaceOUI, TimeShift: s.TimeShift, Held: held,
		// In the form of a MAC's pseudonym a serial would be one that the run did not write for an address.
		Reported: func(t string) bool { return len(scan.Except(t, false, (&scanner{}).pseudonym)) > 0 }}
}

// collectPaired is collect for a run with no --in: the paired inputs' originals alone.
func (r *runner) collectPaired(s *settings, o *options, carried []mapLine, pr *paired) (*job, error) {
	vocab, err := rules.Shipped()
	if err != nil {
		return nil, refusal(exit.Internal, "the vocabulary could not be read")
	}
	c := newCollector(o.set, vocab)
	c.times = newMoments(s.TimeShift)
	if err := c.carry(carried); err != nil {
		return nil, exit.Usagef("the identity map holds a line no collection makes")
	}
	if err := pr.collect(c, o.set, !s.KeepLogs); err != nil {
		return nil, err
	}
	j := &job{runner: r, set: o.set, deny: o.deny, waivers: o.waivers, key: o.key, opts: s.draw(carried), c: c, lim: s.lim}
	if err := j.draw(); err != nil {
		return nil, err
	}
	if !sameDraw(carried, c.carriedAt, c.list, j.plan) {
		return nil, exit.Usagef("the identity map's pseudonyms are not this run's")
	}
	return j, nil
}

// reserveMap makes the directory --emit-map names, and registers it for removal
// unless the run exits 0 or 1.
func (r *runner) reserveMap(s *settings) (string, error) {
	if s.EmitMap == "" {
		return "", nil
	}
	dir, err := makeMapDir(s.EmitMap, r.clk.Now())
	if err != nil {
		return "", err
	}
	r.maps = append(r.maps, removing(dir))
	return dir, nil
}

// deliver takes the marker off an output with no open finding and, for a default output, moves it from staging to its
// destination. An output with open findings stays in staging, marked.
func (r *runner) deliver(pl *placement, m *made, open int) error {
	promoted := false
	if open == 0 {
		line, err := os.ReadFile(m.marked)
		if err == nil {
			err = unmark(filepath.Dir(m.marked))
		}
		if err != nil {
			return refusal(exit.Internal, "the marker could not be removed")
		}
		// A capture's marker comes off only on exit 0: the output goes back where a failed move leaves it, marked.
		r.remark = func() {
			if promoted {
				if uerr := unpromote(pl.root, m.staged, pl.dest, m.report, pl.repDest); uerr != nil {
					r.say("the output could not be moved back to staging")
				}
			}
			if !pl.explicit {
				r.say("output left in staging at %s", m.out)
			}
			if merr := atrest.WriteFile(m.marked, line); merr != nil {
				r.say("the output could not be marked again")
			}
		}
	}
	if pl.explicit {
		return nil
	}
	step("staged", m.staged)
	if open > 0 {
		r.say("output left in staging at %s", m.out)
		return nil
	}
	if err := promote(pl.root, m.staged, pl.dest, m.report, pl.repDest); err != nil {
		return refusal(exit.Internal, "the output could not be moved to its destination")
	}
	promoted = true
	step("promoted", pl.dest)
	return nil
}

// removing makes f remove path, whatever it is. It never takes away a directory above path: another run may be using it.
func removing(path string) func() {
	return func() { os.RemoveAll(path) }
}

// summary says where the report is, what it lists that no rule knows, and which originals the output kept.
func (j *job) summary(report string) {
	j.say("report %s", report)
	j.say("review the report before sharing the output")
	if j.told > 0 {
		j.say("no rule knows what %d texts of the output hold: read them in the report's kept", j.told)
	}
	for _, k := range j.kept {
		j.say("kept %s in %q at %q", strings.TrimPrefix(k.Matcher, keptPrefix), k.File, k.Pointer)
	}
}
