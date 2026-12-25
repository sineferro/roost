// SPDX-License-Identifier: BSD-3-Clause

package toolfile

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

func invalid(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

var (
	// braces is what a text holds in braces; a brace outside one is no placeholder.
	braces  = regexp.MustCompile(`\{[^{}]*\}`)
	sumForm = regexp.MustCompile(`^[0-9a-f]{64}$`)
	envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
	// Auths are the ways a run gives a program its login, by the word a step and a tool file have for each.
	Auths = []string{"basic", "session", "token"}
	// outputs are the forms of what a tool writes.
	outputs = []string{"json", "text"}
)

// valid checks what decoding cannot: the tool is found one way, its limits hold, its paths are clean, its texts hold no
// control byte, and every placeholder is of the closed set and in its place.
func (t *Tool) valid() error {
	var installed []string // what a prebuilt tool has no directory for
	switch b, p := t.Build, t.Prebuilt; {
	case b == nil && p == nil:
		return invalid("", "neither build nor prebuilt")
	case b != nil && p != nil:
		return invalid("/prebuilt", "a prebuilt beside a build")
	case !slices.Contains(outputs, t.Output):
		return invalid("/output", "an output that is neither json nor text")
	case p != nil:
		if err := p.valid(); err != nil {
			return fault.Under(err, "prebuilt")
		}
	default:
		if err := b.valid(); err != nil {
			return fault.Under(err, "build")
		}
		installed = []string{"{install}"}
	}
	return fault.Under(t.Run.valid(installed), "run")
}

func (p *Prebuilt) valid() error {
	if err := text(p.Path); err != nil {
		return fault.Under(err, "path")
	}
	switch {
	case !path.IsAbs(p.Path) || path.Clean(p.Path) != p.Path || p.Path == "/":
		return invalid("/path", "a prebuilt path that is not absolute and clean")
	case !sumForm.MatchString(p.SHA256):
		return invalid("/sha256", "a sha256 that is not 64 lower-case hex digits")
	}
	return nil
}

func (b *Build) valid() error {
	switch {
	case b.Src != "" && !naming.ValidShort(b.Src):
		return invalid("/src", "a src that is not the name of a directory")
	case len(b.Steps) < 1 || len(b.Steps) > maxBuildSteps:
		return invalid("/steps", "not 1 to 16 build steps")
	}
	if err := fault.Each("steps", b.Steps, func(argv []string) error {
		switch {
		case len(argv) < 1 || len(argv) > maxArgv:
			return invalid("", "not 1 to 64 arguments")
		case argv[0] == "":
			return invalid("/0", "a command of no name")
		}
		return texts(argv, "{install}", "{src}")
	}); err != nil {
		return err
	}
	if err := text(b.Exe); err != nil {
		return fault.Under(err, "exe")
	}
	switch {
	case !cleanRelative(b.Exe):
		return invalid("/exe", "an exe that is not a clean relative path")
	case b.Timeout != nil && !within(time.Duration(*b.Timeout), maxBuildTime):
		return invalid("/timeout", "a timeout that is not above 0s and at most 1h")
	}
	return nil
}

// within says whether d is more than nothing and at most most.
func within(d, most time.Duration) bool { return d > 0 && d <= most }

// cleanRelative says whether p is a path that stays under the directory it is relative to, as written clean.
func cleanRelative(p string) bool {
	return p != "" && !path.IsAbs(p) && path.Clean(p) == p && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

// valid checks how a run is made: what its arguments, an authentication's and an env value may hold differ, installed being
// what the tool's build adds to the first and the last.
func (r *Run) valid(installed []string) error {
	if len(r.Argv) < 1 || len(r.Argv) > maxArgv {
		return invalid("/argv", "not 1 to 64 arguments")
	}
	if err := texts(r.Argv, append([]string{"{args}", "{auth}", "{data}", "{addr}", "{url}"}, installed...)...); err != nil {
		return fault.Under(err, "argv")
	}
	for _, p := range []string{"{args}", "{auth}", "{data}"} {
		if err := once(r.Argv, p); err != nil {
			return fault.Under(err, "argv")
		}
	}
	if len(r.Auth) == 0 {
		return invalid("/auth", "no authentication")
	}
	if err := fault.Values("auth", r.Auth, func(word string, argv []string) error {
		file := "{login-file}"
		switch {
		case !slices.Contains(Auths, word):
			return invalid("", "an authentication that is none of basic, session and token")
		case len(argv) > maxFragment:
			return invalid("", "more than 16 arguments")
		case word == "token":
			file = "{token-file}"
		}
		return texts(argv, file)
	}); err != nil {
		return err
	}
	if len(r.Env) > maxEnv {
		return invalid("/env", "more than 32 variables")
	}
	if err := fault.Values("env", r.Env, func(name, v string) error {
		if !envName.MatchString(name) {
			return invalid("", "a variable's name that is not capitals, digits and underscores, 64 at most")
		}
		return text(v, append([]string{"{addr}", "{url}"}, installed...)...)
	}); err != nil {
		return err
	}
	if r.Timeout != nil && !within(time.Duration(*r.Timeout), maxRunTime) {
		return invalid("/timeout", "a timeout that is not above 0s and at most 15m")
	}
	return nil
}

// texts is the first refusal of the arguments, at its index.
func texts(argv []string, allowed ...string) error {
	for i, s := range argv {
		if err := text(s, allowed...); err != nil {
			return fault.Under(err, strconv.Itoa(i))
		}
	}
	return nil
}

// text checks a text a program is given: its length, that it can be given at all, and that each brace in it is part of a
// placeholder among allowed.
func text(s string, allowed ...string) error {
	switch {
	case len(s) > maxText:
		return invalid("", "a text over 1 KiB")
	case strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return invalid("", "a text holding a control byte")
	case slices.ContainsFunc(braces.FindAllString(s, -1), func(p string) bool { return !slices.Contains(allowed, p) }):
		return invalid("", "a placeholder that has no value here")
	case strings.ContainsAny(braces.ReplaceAllString(s, ""), "{}"):
		return invalid("", "a brace that is no placeholder")
	}
	return nil
}

// once checks that the placeholder is one whole argument, and in no other; {data} alone may be left out.
func once(argv []string, p string) error {
	seen := false
	for i, a := range argv {
		switch {
		case a == p && seen:
			return invalid("/"+strconv.Itoa(i), "a placeholder repeated")
		case a != p && strings.Contains(a, p):
			return invalid("/"+strconv.Itoa(i), "a placeholder that must be a whole argument")
		}
		seen = seen || a == p
	}
	if !seen && p != "{data}" {
		return invalid("", "no argument "+p)
	}
	return nil
}
