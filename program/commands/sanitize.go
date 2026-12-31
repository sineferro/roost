// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/logx"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
)

const (
	maxInputHelp = "the most bytes a capture directory's files and bodies may total; raises 4 GiB"
	maxBodyHelp  = "the most bytes of one body of a capture directory; raises 64 MiB, up to 1 GiB"
)

// rulesHelp is the help of a setting that names rule files.
const rulesHelp = "names of rule files, embedded in the binary or in the roost's sanitizer directory, comma-separated; " +
	"base is always applied"

// everySanitizeFlags are the settings that every command which sanitizes takes, capture and record among them.
var everySanitizeFlags = []config.Flag{
	{Name: "key", Env: "{env}KEY", Help: "a file of 32 random bytes, private to its owner, outside any git work tree; " +
		"optional: without it the run draws a key and throws it away, so its pseudonyms cannot be matched later"},
	{Name: "rules", Help: rulesHelp},
	{Name: "denylist", Where: config.Config, Help: "a file of words the residual scan reports, one per line"},
	{Name: "waivers", Where: config.Config, Help: "a file of waivers for residual findings"},
}

// keepLogsFlag is of a run that sanitizes a capture's bodies.
var keepLogsFlag = config.Flag{Name: "keep-logs", Where: config.Config, Default: "false", Kind: config.Bool,
	Help: "keep log entries, swept in place, instead of dropping them"}

// The ceilings' defaults, as the flags write them.
var (
	maxInputDefault = strconv.Itoa(capdir.DefaultTotal)
	maxBodyDefault  = strconv.Itoa(capdir.DefaultBody)
)

var captureSanitizeFlags = readFrom("denylist", config.Anywhere, slices.Concat([]config.Flag{
	{Name: "in", Help: "a capture directory or directory of IPMI dumps or of in-band output; required"},
	{Name: "tools", Help: "the files of --in that hold in-band output, each as FILE=TOOL, comma-separated, where TOOL is " +
		"lspci, lspci-vvv, lshw.json, dmidecode or sys-devices; default: the files that have a tool's name"},
	{Name: "out", Help: "the output, in the input's form; default: staged in the roost and moved into it when clean"},
	{Name: "roost", Env: "{env}ROOST", Help: "the roost a default output goes into, required without --out, and whose " +
		"sanitizer directory holds the rule files --rules names"},
}, everySanitizeFlags, []config.Flag{
	{Name: "report", Help: "the report file; default <output name>.sanitize-report.json beside the output; inside a git " +
		"work tree it must be git-ignored"},
	keepLogsFlag,
	{Name: "replace-oui", Where: config.Config, Default: "false", Kind: config.Bool,
		Help: "replace each MAC's OUI with 02:5A:5A"},
	{Name: "time-shift", Where: config.Config, Default: "0s", Kind: config.Duration,
		Help: "add this, in whole seconds, to the times that tell when the input was taken: the dates in HTTP headers, the " +
			"start and end of a run, and in bodies the times that a machine's clock wrote or that a part was made at, with " +
			"their copies; it hides dates as well as it can, so read the report's review before sharing; IPMI dumps, " +
			"in-band output and metrics keep theirs, which it lists"},
	{Name: "drop-etags", Where: config.Config, Default: "false", Kind: config.Bool,
		Help: "drop the ETag of each body the run changed, which hashes the original values"},
	{Name: "max-input", Where: config.Config, Default: maxInputDefault, Help: maxInputHelp},
	{Name: "max-body", Where: config.Config, Default: maxBodyDefault, Help: maxBodyHelp},
	{Name: "trace", Help: "a recorded trace directory taken with the input, sanitized with the same mapping"},
	{Name: "trace-out", Help: "the trace's output, a new directory; required with --trace"},
	{Name: "metrics", Help: "an exporter /metrics file taken with the input, sanitized with the same mapping"},
	{Name: "metrics-out", Help: "the metrics file's output, a new file; required with --metrics"},
	{Name: "config", Where: config.Alone, Help: "YAML file of flag values"},
}))

// readFrom are flags with one of them read from where.
func readFrom(name string, where config.Where, flags []config.Flag) []config.Flag {
	flags = slices.Clone(flags)
	for i := range flags {
		if flags[i].Name == name {
			flags[i].Where = where
		}
	}
	return flags
}

// recordSanitizeFlags are the settings of a run on a trace or metrics file alone, those it shares with a run on a capture
// among them.
var recordSanitizeFlags = append([]config.Flag{
	{Name: "trace", Help: "a recorded trace directory"},
	{Name: "trace-out", Help: "the trace's output, a new directory; required with --trace"},
	{Name: "metrics", Help: "an exporter /metrics file"},
	{Name: "metrics-out", Help: "the metrics file's output, a new file; required with --metrics"},
	{Name: "roost", Env: "{env}ROOST", Help: "the roost whose sanitizer directory holds the rule files --rules names"},
}, slices.DeleteFunc(readFrom("denylist", config.Config, captureSanitizeFlags), func(f config.Flag) bool {
	return slices.Contains([]string{"in", "tools", "out", "roost", "drop-etags", "trace", "trace-out", "metrics",
		"metrics-out"}, f.Name)
})...)

// captureVerifyFlags are read from the command line alone, but for the roost.
var captureVerifyFlags = []config.Flag{
	{Name: "in", Help: "the sanitized output: a capture directory or directory of IPMI dumps or of in-band output; required"},
	{Name: "roost", Env: "{env}ROOST", Help: "the roost whose sanitizer directory holds the rule files the output was made with"},
	{Name: "rules", Help: rulesHelp + "; default: those the output's report lists"},
	{Name: "denylist", Help: "a file of words the residual scan reports, one per line"},
	{Name: "waivers", Help: "a file of waivers for residual findings"},
	{Name: "max-input", Default: maxInputDefault, Type: "bytes", Help: maxInputHelp},
	{Name: "max-body", Default: maxBodyDefault, Type: "bytes", Help: maxBodyHelp},
}

// stoppable is do on a ctx that one of exit.Signals ends, so that a sanitize run takes back what it had written. A second signal
// ends the process as it would have without.
func stoppable(ctx context.Context, do func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(ctx, exit.Signals()...)
	defer stop()
	freed := stoppableHook(ctx)
	defer context.AfterFunc(ctx, func() {
		stop()
		freed()
	})()
	return do(ctx)
}

func captureSanitize(ctx context.Context, env config.Env, set map[string]string) error {
	name := env.Program.Words("{program} capture sanitize")
	st, eff, err := sanitizeSettings(name, env, captureSanitizeFlags, set)
	if err != nil {
		return err
	}
	st.Began = func() {
		attrs := make([]slog.Attr, 0, len(captureSanitizeFlags))
		for _, f := range captureSanitizeFlags {
			if f.Where != config.Alone {
				v := eff[f.Name]
				attrs = append(attrs, slog.Group(f.Name, "value", cmp.Or(v.Val, f.Default), "source", cmp.Or(v.From, "default")))
			}
		}
		sanitizeLog(env.Stderr).Info("config", "settings", slog.GroupValue(attrs...))
		noteOwnKey(env.Stderr, st)
	}
	err = sanitize.Run(ctx, eff["in"].Val, st)
	if errors.Is(err, sanitize.ErrNoInput) {
		return exit.Usagef("--in is required: a trace or metrics file alone is sanitized by %s",
			env.Program.Words("{program} record sanitize"))
	}
	return err
}

func recordSanitize(ctx context.Context, env config.Env, set map[string]string) error {
	st, _, err := sanitizeSettings(env.Program.Words("{program} record sanitize"), env, recordSanitizeFlags, set)
	if err != nil {
		return err
	}
	st.Began = func() { noteOwnKey(env.Stderr, st) }
	return sanitize.RunPaired(ctx, st)
}

// unreported is what a verify of an output without its report says of its answer.
const unreported = "this cannot vouch that --in is a sanitized output. Checked: identifiers by their shape, credentials by " +
	"their name and shape, the hosts and users that a capture's members name, and the words of --denylist. Not checked: a " +
	"serial number or any other word that has no shape of its own"

func captureVerify(ctx context.Context, env config.Env, set map[string]string) error {
	name := env.Program.Words("{program} capture verify")
	eff, err := env.Settings(captureVerifyFlags, set)
	if err != nil {
		return badSettings(name)
	}
	v, err := sanitize.VerifyOutput(ctx, sanitize.Output{In: eff["in"].Val, Roost: eff["roost"].Val,
		Rules: ruleNames(eff["rules"].Val), Denylist: eff["denylist"].Val, Waivers: eff["waivers"].Val,
		MaxInput: ceiling(eff["max-input"].Val), MaxBody: ceiling(eff["max-body"].Val)})
	if v.Unreported {
		fmt.Fprintf(env.Stderr, "%s: no report beside --in, so no rule file is held to its digest\n", name)
		fmt.Fprintf(env.Stderr, "%s: %s\n", name, unreported)
	}
	if v.Unstamped {
		fmt.Fprintf(env.Stderr, "%s: --in has %s\n", name, capdir.Unstamped)
	}
	bases{"": v}.tell(env.Stderr, name)
	if n := len(v.Unproved); n > 0 {
		fmt.Fprintf(env.Stderr, "%s: no report beside --in lists the MAC pseudonyms written, so nothing says whether the %d "+
			"addresses in the form of one are pseudonyms or originals: the first is in %q at %q\n", name, n, v.Unproved[0].File,
			v.Unproved[0].Pointer)
	}
	if n := len(v.Set); n > 0 {
		fmt.Fprintf(env.Stderr, "%s: the map beside --in says that %d variables were filled with values that are no stand-ins, "+
			"%s among them: they are no findings, so be sure that they are made up\n", name, n, v.Set[0])
	}
	for _, f := range v.Findings {
		fmt.Fprintf(env.Stderr, "%s: %s\n", name, f)
	}
	if errors.Is(err, sanitize.ErrNoInput) {
		return exit.Usagef("--in is required")
	}
	return err
}

// badSettings is the refusal of a setting or a settings file the command name cannot take.
func badSettings(name string) error {
	return exit.Usagef("a setting or the settings file is not as required: see %s --help", name)
}

// sanitizeSettings are the settings of flags for the command name. A setting the table has no row for stays as it is at
// rest. A refusal names no value.
func sanitizeSettings(name string, env config.Env, flags []config.Flag, set map[string]string) (sanitize.Settings,
	config.Effective, error) {
	none := sanitize.Settings{}
	eff, err := env.Settings(flags, set)
	if errors.Is(err, config.ErrFile) {
		return none, nil, exit.Usagef("%v", config.ErrFile)
	}
	if err != nil {
		return none, nil, badSettings(name)
	}
	str := func(name string) string { return eff[name].Val }
	st := sanitize.Settings{Key: str("key"), Rules: ruleNames(str("rules")), Denylist: str("denylist"), Waivers: str("waivers"),
		Roost: str("roost"), Out: str("out"), Report: str("report"),
		Trace: str("trace"), TraceOut: str("trace-out"), Metrics: str("metrics"), MetricsOut: str("metrics-out"),
		MaxInput: ceiling(str("max-input")), MaxBody: ceiling(str("max-body")), Name: name,
		Stdout: env.Stdout, Stderr: env.Stderr}
	for key, v := range map[string]*bool{"keep-logs": &st.KeepLogs, "replace-oui": &st.ReplaceOUI,
		"drop-etags": &st.DropETags} {
		if *v, err = strconv.ParseBool(cmp.Or(str(key), "false")); err != nil {
			return none, nil, badSettings(name)
		}
	}
	if st.Tools, err = toolNames(str("tools")); err != nil {
		return none, nil, err
	}
	if st.TimeShift, err = time.ParseDuration(cmp.Or(str("time-shift"), "0s")); err != nil {
		return none, nil, badSettings(name)
	}
	return st, eff, nil
}

// ruleNames are the names of a --rules, comma-separated.
func ruleNames(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// toolNames are the tool of each file of a --tools.
func toolNames(v string) (map[string]string, error) {
	if v == "" {
		return nil, nil
	}
	tools := map[string]string{}
	for f := range strings.SplitSeq(v, ",") {
		file, tool, ok := strings.Cut(f, "=")
		if _, twice := tools[file]; !ok || file == "" || twice {
			return nil, exit.Usagef("--tools is a list of FILE=TOOL, each file once")
		}
		tools[file] = tool
	}
	return tools, nil
}

// ceiling is a count of bytes, or one below any default, which the sanitizer refuses in its own words, when v is none:
// zero is no count either, for the sanitizer takes it for the default.
func ceiling(v string) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n == 0 {
		return -1
	}
	return n
}

func sanitizeLog(w io.Writer) *slog.Logger {
	return logx.New(w, clock.Real(), "sanitize", "local", "sanitize", nil)
}

// noteOwnKey says that a run given no key draws its own, whose pseudonyms no later run can match.
func noteOwnKey(w io.Writer, st sanitize.Settings) {
	if st.Key == "" {
		sanitizeLog(w).Info(sanitize.OwnKey)
	}
}
