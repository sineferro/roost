// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
)

// captureFlags are the capture command's: the capture's own settings, then those of its sanitize phase, the key's path from
// the environment too, and then --raw, --insecure, --config and --resume, read from the command line alone: a directory named
// in the environment or a file would go on with a capture the operator did not ask for, and only the operator skips
// sanitizing or verifying.
var captureFlags = slices.Concat(capture.Flags(), sanitizePhaseFlags(), []config.Flag{
	{Name: "raw", Type: "bool", Bare: "true", Where: config.Alone, Help: "write the raw capture only, and sanitize nothing"},
	{Name: "insecure", Type: "bool", Bare: "true", Where: config.Alone,
		Help: "take the target's certificate unverified when nothing pins it"},
	{Name: "config", Where: config.Alone, Help: "YAML file of flag values"},
	{Name: "resume", Where: config.Alone,
		Help: "a capture directory to go on with; --target is required with it, and only --max-requests, --max-runtime, " +
			"--tls-fingerprint, --insecure, --roost, --key, --rules, --out, --raw and --config may be given beside them"},
})

// sanitizePhaseFlags are sanitize's own rows of the settings a run sanitizes with, so their help and their sources are
// written once.
func sanitizePhaseFlags() []config.Flag {
	var flags []config.Flag
	for _, f := range everySanitizeFlags {
		if f.Name == "rules" {
			f.Help += "; those the --family file names come first"
		}
		flags = append(flags, f)
	}
	return append(flags, keepLogsFlag)
}

// configureCapture resolves and validates the settings, settles the sanitize phase unless --raw is given, asks for
// credentials, and makes the output directory last, so a usage error leaves nothing behind; only then does it dump the
// settings, so a refused value is never shown.
func configureCapture(ctx context.Context, env config.Env, set map[string]string, log *slog.Logger) (*capture.Run,
	*sanitize.Plan, error) {
	eff, err := env.Settings(captureFlags, set)
	if err != nil {
		return nil, nil, err
	}
	table, err := families(eff["roost"])
	if err != nil {
		return nil, nil, err
	}
	rawSet, err := alone(set, "raw")
	if err != nil {
		return nil, nil, err
	}
	raw := rawSet.Val == "true"
	insecure, err := alone(set, "insecure")
	if err != nil {
		return nil, nil, err
	}
	roots, err := trusted(eff, insecure.Val == "true")
	if err != nil {
		return nil, nil, err
	}
	if dir, ok := set["resume"]; ok {
		run, plan, err := resumedCapture(ctx, env, log, eff, table, dir, rawSet, insecure)
		if err == nil {
			run.Insecure, run.RootCAs = insecure.Val == "true", roots
		}
		return run, plan, err
	}
	run, err := capture.Load(eff, table)
	if err != nil {
		return nil, nil, err
	}
	onNetwork(run)
	run.Insecure, run.RootCAs = insecure.Val == "true", roots
	// The raw capture is kept in the roost unless --raw names where it goes: nothing defaults into the working
	// directory.
	out := eff["out"].Val
	switch {
	case !raw && eff["roost"].Val == "":
		return nil, nil, exit.Usagef("--roost is required unless --raw: the raw capture is kept in the roost")
	case raw && eff["roost"].Val == "" && out == "":
		return nil, nil, exit.Usagef("--out or --roost is required: the capture goes into a roost by default")
	case !raw:
		out = ""
	}
	plan, err := sanitizing(env, eff, raw, table.Rules[run.FamilyName].Sanitizer)
	if err != nil {
		return nil, nil, err
	}
	stdin, _ := env.Stdin.(*os.File)
	stderr, _ := env.Stderr.(*os.File)
	if run.Auth.User, run.Auth.Password, err = credentials(ctx, env.Program, eff["user"], eff["password"], stdin,
		stderr); err != nil {
		return nil, nil, err
	}
	dir, err := atrest.Open(eff["roost"].Val, out, run.Platform, run.Clock.Now())
	if errors.Is(err, atrest.ErrExists) && out != "" && capdir.Unbegun(out) {
		dir, err = atrest.Retake(out)
	}
	if err != nil {
		return nil, nil, err
	}
	run.Out = capture.Dir(dir)
	log.Info("config", "settings", dump(eff, "", rawSet, insecure))
	if plan != nil && eff["key"].Val == "" {
		log.Info(sanitize.OwnKey)
	}
	return run, plan, nil
}

// onNetwork gives run the clock and the network of the machine the command runs on.
func onNetwork(run *capture.Run) {
	run.Clock, run.Dial, run.Resolver = clockHook(clock.Real()), dialHook((&net.Dialer{}).DialContext), net.DefaultResolver
}

// sanitizing settles the sanitize phase of a run that is not --raw, with the rule files its family names and then the
// ones --rules names. A run that is --raw takes no sanitize setting from its command line, which would read as a run that
// sanitizes; one from the environment or the file it ignores, so a standing key does not make --raw unusable.
func sanitizing(env config.Env, eff config.Effective, raw bool, family []string) (*sanitize.Plan, error) {
	if raw {
		for _, name := range []string{"key", "rules"} {
			if eff[name].From == "flag" {
				return nil, exit.Usagef("--%s cannot be given with --raw: the run sanitizes nothing", name)
			}
		}
		return nil, nil
	}
	named := family
	if v := eff["rules"].Val; v != "" {
		named = append(slices.Clone(family), strings.Split(v, ",")...)
	}
	keepLogs, err := strconv.ParseBool(eff["keep-logs"].Val)
	if err != nil {
		return nil, exit.Usagef("keep-logs is a boolean")
	}
	return sanitize.Prepare(sanitize.Settings{Key: eff["key"].Val, Rules: named, KeepLogs: keepLogs,
		Denylist: eff["denylist"].Val, Waivers: eff["waivers"].Val, Out: eff["out"].Val, Roost: eff["roost"].Val,
		Name: env.Program.Words("{program} capture sanitize"), Stdout: env.Stdout})
}

// families are the built-in baselines and the families of the roost the setting names, if any: one not
// there is a usage error, and one that is not a roost is refused.
func families(v config.Value) (profile.Table, error) {
	t, err := roostdir.FamilyTable(v.Val)
	switch {
	case errors.Is(err, roostdir.ErrNoDir):
		return profile.Table{}, exit.Usagef("--roost names no directory")
	case err != nil:
		return profile.Table{}, &exit.Error{Kind: exit.Policy,
			Err: errors.New("--roost is refused: " + strings.TrimPrefix(err.Error(), "roost: "))}
	}
	return t, nil
}

// resumedCapture configures a resume: every setting from the capture's journal, but for the caps, which may
// only be raised, and the leaf to pin; and the target, which must be the recorded one. Its sanitize phase, unless
// --raw is given, is settled afresh, as a first run's is.
func resumedCapture(ctx context.Context, env config.Env, log *slog.Logger, eff config.Effective, table profile.Table, dir string,
	rawSet, insecure config.Value) (*capture.Run, *sanitize.Plan, error) {
	raw := rawSet.Val == "true"
	// The sanitize phase's settings are no resumed run's to refuse, nor is --out, which names that phase's output; with
	// --raw it would name the raw one, which --resume names.
	own := maps.Clone(eff)
	for _, name := range []string{"key", "rules"} {
		delete(own, name)
	}
	if !raw {
		delete(own, "out")
	}
	run, inForce, err := capture.Reopen(dir, own, table)
	if err != nil {
		return nil, nil, err
	}
	onNetwork(run)
	if err := run.Check(); err != nil {
		return nil, nil, err
	}
	// The sanitized output is the command line's alone, as every setting the first run could have given is.
	if eff["out"].From != "flag" {
		eff["out"] = config.Value{From: "default"}
	}
	plan, err := sanitizing(env, eff, raw, table.Rules[run.FamilyName].Sanitizer)
	if err != nil {
		return nil, nil, err
	}
	log.Info("resuming", "target", run.Target.String(), "auth", inForce["auth"].Val, "leafSha256",
		hex.EncodeToString(run.Pin))
	stdin, _ := env.Stdin.(*os.File)
	stderr, _ := env.Stderr.(*os.File)
	if run.Auth.User, run.Auth.Password, err = credentials(ctx, env.Program, eff["user"], eff["password"], stdin,
		stderr); err != nil {
		return nil, nil, err
	}
	for _, name := range []string{"key", "rules", "out", keepLogsFlag.Name} {
		inForce[name] = eff[name]
	}
	log.Info("config", "settings", dump(inForce, dir, rawSet, insecure))
	if plan != nil && eff["key"].Val == "" {
		log.Info(sanitize.OwnKey)
	}
	return run, plan, nil
}

// dump is every flag's value and its source, by name, for one log line; a flag nothing sets has its
// empty default. --resume, --raw and --insecure are flags alone.
func dump(eff config.Effective, resume string, raw, insecure config.Value) slog.Value {
	attrs := make([]slog.Attr, 0, len(captureFlags))
	for _, f := range captureFlags {
		if f.Where == config.Alone || f.Secret {
			continue
		}
		v := eff[f.Name]
		attrs = append(attrs, slog.Group(f.Name, "value", v.Val, "source", cmp.Or(v.From, "default")))
	}
	from := "default"
	if resume != "" {
		from = "flag"
	}
	attrs = append(attrs, slog.Group("resume", "value", resume, "source", from))
	return slog.GroupValue(append(attrs, slog.Group("raw", "value", raw.Val, "source", raw.From),
		slog.Group("insecure", "value", insecure.Val, "source", insecure.From))...)
}

// alone is the boolean flag name of the command line alone, as set gives it or false, and its source.
func alone(set map[string]string, name string) (config.Value, error) {
	v, given := set[name]
	b, err := strconv.ParseBool(cmp.Or(v, "false"))
	if err != nil {
		return config.Value{}, exit.Usagef("--%s is a boolean", name)
	}
	from := "default"
	if given {
		from = "flag"
	}
	return config.Value{Val: strconv.FormatBool(b), From: from}, nil
}

// maxCAFile bounds the ca file: certificates are small.
const maxCAFile = 1 << 20

// trusted is how a run takes the target's certificate when nothing pins it: verified by the CAs the ca file holds, by
// the system's when it names none, or unverified with --insecure.
func trusted(eff config.Effective, insecure bool) (*x509.CertPool, error) {
	ca := eff["ca"].Val
	switch {
	case ca == "":
		return nil, nil
	case insecure:
		return nil, exit.Usagef("ca and --insecure are not taken together")
	}
	data, err := atrest.ReadFile(ca, maxCAFile)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, exit.Usagef("ca names no file of certificates")
	}
	return roots, nil
}
