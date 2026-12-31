// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/logx"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
)

// exitUnsanitized is the exit of a run whose capture is complete but whose sanitizing did not finish.
const exitUnsanitized exit.Kind = 13

// processOrder ranks the conditions a run that sanitizes can end with, most severe first: a session left on the BMC
// before an output that stays marked or is taken away, which leaves nothing unsafe.
var processOrder = append(capture.Precedence(), exitUnsanitized, exit.Findings)

// captureExits are the exit codes of the capture command, as its help lists them.
var captureExits = []exit.Row{
	{Kind: exit.OK, Words: "complete and sanitized clean; the session deleted"},
	{Kind: exit.Findings, Words: "complete, but the sanitized output has residual findings: it stays marked, see the report"},
	{Kind: exit.Usage, Words: "usage or configuration error; nothing sent"},
	{Kind: exit.Unreachable,
		Words: "target unreachable, a login answered with no 2xx, 401 or 403 or with a 2xx cut short, or its leaf certificate " +
			"not pinned or not trusted"},
	{Kind: exit.Policy, Words: "refused by policy: the safety guard tripped, a bug; or a --roost that is no roost"},
	{Kind: exit.Internal, Words: "internal error"},
	{Kind: capture.ExitPartial,
		Words: "partial, not sanitized: stopped by the load contract, a request, runtime, log, body or line cap, a signal, " +
			"a session the BMC dropped, or a write error"},
	{Kind: capture.ExitAuth,
		Words: "authentication failed: the login answered 401 or 403, a resource read before came to answer 401, " +
			"or none could be read"},
	{Kind: capture.ExitLogout, Words: "complete, but the logout failed: a session may be left on the BMC"},
	{Kind: exitUnsanitized,
		Words: "complete, but sanitizing did not finish: the raw capture is kept; run {program} capture sanitize"},
}

// captureLog is the log of a run on standard error, in which no line carries the credential and challenge headers or the
// password.
func captureLog(env config.Env) *slog.Logger {
	return logx.New(env.Stderr, clock.Real(), "capture", "local", "capture", credential.Logged())
}

// outliveReaders keeps the process alive when the reader of its log has gone, as head and an interrupted tee go: the next line
// logged would else end it, a session left on the BMC or a client cut off. A log that is not the process's own has no such
// reader, and a test that runs a command in a synctest bubble must not leave a channel of the bubble with the process's signals.
func outliveReaders(env config.Env) {
	if env.Stderr == os.Stderr {
		program.OutliveReaders()
	}
}

// runCapture is the capture command, given the flags set, by name. Its error carries the run's exit code (exit.Code).
func runCapture(ctx context.Context, env config.Env, set map[string]string) error {
	outliveReaders(env)
	ctx, abandon, stop := signals(ctx)
	defer stop()
	log := captureLog(env)
	run, plan, err := configureCapture(ctx, env, set, log)
	if err != nil {
		return err
	}
	run.Abandon, run.Log, run.Hold = abandon, log, plan != nil
	log.Info("run started", "target", run.Target.String(), "platform", run.Platform, "out", run.Out.Path)
	sum, err := run.Do(ctx)
	if sum.Held != nil {
		defer sum.Held.Close()
	}
	if err == nil {
		level, attrs := slog.LevelInfo, []any{"stop", sum.Stop, "exit", sum.Exit}
		if sum.Stop != capdir.StopComplete {
			level = slog.LevelError
		}
		if sum.Leaf != "" {
			attrs = append(attrs, "leafSha256", sum.Leaf)
		}
		log.Log(ctx, level, "run ended", attrs...)
	}
	if sum.Stop == capdir.StopWriteError || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		log.Error("the output could not be written", "hint",
			"see that its disk has room, then resume the capture, or start again if it made no request")
	}
	if sum.Logout != nil {
		hint := "the session may need deleting by hand: the capture's request log names it"
		if errors.Is(sum.Logout, capture.ErrUnnamed) {
			hint = "no file of the capture names a session whose login had no answer: look for it in the BMC's own list of " +
				"sessions, or wait until the BMC ends it; the request log names any other that is left"
		}
		log.Error("logout failed", "error", sum.Logout.Error(), "hint", hint)
	}
	if err != nil && exit.Code(err) == int(exit.Usage) {
		return err
	}
	if err != nil {
		return &exit.Error{Kind: exit.Internal, Err: err}
	}
	phase := exit.OK
	switch {
	case sum.Removed:
		log.Error("nothing was kept: the certificate was refused at first contact")
	case plan == nil:
	case sum.Stop != capdir.StopComplete && sum.Ended:
		log.Error("not sanitized: the capture ended unfinished, and cannot be resumed", "stop", sum.Stop)
	case sum.Stop != capdir.StopComplete:
		log.Error("not sanitized: the capture is partial", "hint", "resume it, and it is sanitized once complete")
	default:
		phase = sanitized(ctx, env.Program, plan, run.Out.Path, log)
	}
	switch k := exit.Resolve(processOrder, exit.Kind(sum.Exit), phase); k {
	case exit.OK:
		return nil
	case exit.Kind(sum.Exit):
		return &exit.Error{Kind: k, Err: fmt.Errorf("stopped: %s", sum.Stop)}
	case exit.Findings:
		return &exit.Error{Kind: k, Err: errors.New("the sanitized output has residual findings: see the report")}
	case exitUnsanitized:
		return &exit.Error{Kind: k, Err: errors.New("sanitizing did not finish: the raw capture is kept")}
	default:
		return &exit.Error{Kind: k}
	}
}

// sanitized is the sanitize phase of a complete capture at raw, which the run still holds, and the exit it ends with.
// A failure the operator can fix leaves the raw capture to sanitize again.
func sanitized(ctx context.Context, program config.Program, plan *sanitize.Plan, raw string, log *slog.Logger) exit.Kind {
	phaseHook()
	err := plan.Run(ctx, raw, true)
	kept := program.Words("the raw capture is kept: run {program} capture sanitize on it")
	switch k := exit.Kind(exit.Code(err)); k {
	case exit.OK:
		log.Info("sanitized")
		return k
	case exit.Findings:
		log.Warn("sanitized with residual findings: the output stays marked", "hint", "see the report")
		return k
	case exit.Internal:
		attrs := []any{"hint", kept}
		if why := exit.Reason(err); why != "" {
			attrs = append(attrs, "error", why)
		}
		log.Error("not sanitized: an internal error", attrs...)
		return k
	default:
		log.Error("not sanitized", "error", err.Error(), "hint", kept)
		return exitUnsanitized
	}
}

// signals is ctx ended by the first of exit.Signals, and a channel the second closes, after which one ends the process,
// as it does by default; stop lets both go.
func signals(parent context.Context) (ctx context.Context, second <-chan struct{}, stop func()) {
	caught := make(chan os.Signal, 2)
	signal.Notify(caught, exit.Signals()...)
	ctx, cancel := context.WithCancel(parent)
	again, done := make(chan struct{}), make(chan struct{})
	go func() {
		for _, end := range []func(){cancel, func() { signal.Stop(caught); close(again) }} {
			select {
			case <-caught:
				end()
			case <-done:
				return
			}
		}
	}()
	return ctx, again, func() {
		signal.Stop(caught)
		close(done)
		cancel()
	}
}
