// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/program/exit"
)

// maxFile is the most bytes a settings file holds.
const maxFile = 1 << 20

// ErrFile is the refusal of a --config that names anything but a regular file of at most 1 MiB, read without
// waiting on it. Its words name no path.
var ErrFile = errors.New("--config names no regular file of at most 1 MiB that can be read")

// Env is what a command takes from its process.
type Env struct {
	// Program is the program the command is of.
	Program        Program
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Getenv reads the environment, which needs a Program whose Env is not empty; nil reads none.
	Getenv func(string) (string, bool)
}

// Kind is how the command line reads a flag's value.
type Kind int

const (
	// Text is any text, checked once it is resolved, as a value from the environment or the file is.
	Text Kind = iota
	// Bool is a boolean the command line checks, true when the flag is given alone.
	Bool
	// Duration is a Go duration the command line checks.
	Duration
)

// Where says which of a setting's sources a command reads.
type Where int

const (
	// Anywhere is a setting of the command line and the file, and of the environment if it names a variable.
	Anywhere Where = iota
	// Config is a setting of the file alone: no flag.
	Config
	// Default is no setting: its default stands, unless a test build lets the file set it.
	Default
	// Alone is a flag of the command line alone, never a setting of the environment or the file: --config itself.
	Alone
)

// Flag is one setting of a command: its name, the text of its default (empty for none), how the command line reads
// it, where it is read, and its help.
type Flag struct {
	Name, Default, Help string
	Kind                Kind
	// Type names a Text value in the help; empty is "string".
	Type string
	// Bare is the value of a Text flag given alone; empty when it takes a value.
	Bare string
	// Env is the one environment variable the setting reads, if any; none is derived from the name. A table that more
	// than one program has begins it with {env}, which Program.Flags fills.
	Env string
	// Secret is a setting from the environment alone, never on the command line or in the file.
	Secret bool
	Where  Where
}

// Settings resolves flags from the given ones (by name, as the command line wrote them), the environment, the file
// the --config flag names and their defaults. A flag read alone is left out, for the command to read from set itself.
func Settings(flags []Flag, set map[string]string, env func(string) (string, bool)) (Effective, error) {
	var file []byte
	hasFile := slices.ContainsFunc(flags, func(f Flag) bool { return f.Name == "config" && f.Where == Alone })
	if path, ok := set["config"]; ok && hasFile {
		var err error
		if file, err = atrest.ReadFile(path, maxFile); err != nil {
			return nil, &exit.Error{Kind: exit.Usage, Err: ErrFile}
		}
	}
	keys := make([]key, 0, len(flags))
	given := maps.Clone(set)
	defaults := map[string]string{}
	var fixed []Flag
	for _, f := range flags {
		if f.Where == Alone {
			delete(given, f.Name)
			continue
		}
		if _, ok := given[f.Name]; ok && f.Where != Anywhere {
			return nil, exit.Usagef("--%s is no flag", f.Name)
		}
		if f.Where == Default && !fileSetsDefaults {
			fixed = append(fixed, f)
			continue
		}
		keys = append(keys, key{Name: f.Name, Env: f.Env, Secret: f.Secret})
		if f.Default != "" {
			defaults[f.Name] = f.Default
		}
	}
	eff, err := resolve(keys, sources{Flags: given, Env: env, File: file, Defaults: defaults})
	if err != nil {
		return nil, err
	}
	for _, f := range fixed {
		eff[f.Name] = Value{Val: f.Default, From: "default"}
	}
	return eff, nil
}

// Settings resolves flags, as the program has them, from the given ones and the environment of e. It refuses an environment
// to read with no prefix for the program's own variables: a table's {env}PASSWORD would be any program's $PASSWORD. It
// tells on standard error of a setting that nothing gives but the variable of the other program that has the command.
func (e Env) Settings(flags []Flag, set map[string]string) (Effective, error) {
	if e.Getenv != nil && e.Program.Env == "" {
		return nil, exit.Internalf("an environment is given, and nothing that the program's own variables begin with")
	}
	flags = e.Program.Flags(flags)
	eff, err := Settings(flags, set, e.Getenv)
	if err == nil {
		e.tellUnread(flags, eff)
	}
	return eff, err
}

// tellUnread tells of the other program's variables that are set where nothing gives the same setting, in one line that
// holds no value: a run without the user's key, say, looks like one with it. It is no refusal, as one shell may serve both.
func (e Env) tellUnread(flags []Flag, eff Effective) {
	if e.Getenv == nil || e.Program.Other == "" {
		return
	}
	var unread, own []string
	for _, f := range flags {
		name, ok := strings.CutPrefix(f.Env, e.Program.Env)
		if v := eff[f.Name]; !ok || v.From == "flag" || v.From == "file" || v.From == "env" && v.Val != "" {
			continue
		}
		if v, set := e.Getenv(e.Program.Other + name); set && v != "" {
			unread, own = append(unread, e.Program.Other+name), append(own, f.Env)
		}
	}
	if len(unread) > 0 {
		fmt.Fprintf(e.Stderr, "%s: warning: no effect from %s: %s reads %s\n", e.Program.Name, strings.Join(unread, ", "),
			e.Program.Name, strings.Join(own, ", "))
	}
}

// Setting is the value of the flag name of flags as set, else its default. A command that reads no environment or file
// reads its flags with it.
func Setting(flags []Flag, set map[string]string, name string) string {
	if v, ok := set[name]; ok {
		return v
	}
	return flags[slices.IndexFunc(flags, func(f Flag) bool { return f.Name == name })].Default
}

// Names are the names of the flags read as where says, in the order of the table.
func Names(flags []Flag, where Where) []string {
	var names []string
	for _, f := range flags {
		if f.Where == where {
			names = append(names, f.Name)
		}
	}
	return names
}
