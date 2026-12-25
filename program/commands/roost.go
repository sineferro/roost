// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

// RoostExits are the exits of the commands of a roost.
func RoostExits() []exit.Row {
	return []exit.Row{
		{Kind: exit.OK, Words: "done"},
		{Kind: exit.Usage, Words: "usage error: a bad flag or argument, or a directory that is not there or cannot be used"},
		{Kind: exit.Policy, Words: "the roost is refused"},
		{Kind: exit.Internal, Words: "internal error"},
	}
}

const roostInitLong = `Make DIR a roost. DIR, absent or empty, gains roost.yaml, the .gitignore and the families and
platforms directories; its parent must exist. init never runs git.`

// Init is the init command of a roost.
func Init() cli.Tool {
	return cli.Tool{Use: "init DIR", Short: "Make a directory a roost", Long: roostInitLong, Exits: RoostExits(), Args: 1,
		Run: func(_ context.Context, _ config.Env, _ map[string]string, args []string) error {
			if len(args) == 0 {
				return exit.Usagef("init takes one directory")
			}
			return RoostExit(roostdir.Init(args[0]))
		}}
}

// RoostFlag names the roost that a command reads.
var RoostFlag = config.Flag{Name: "roost", Env: "{env}ROOST", Default: ".", Help: "the roost; the working directory by default"}

// RoostSettings are env's Settings of a command that reads a roost and has RoostFlag among its flags. The directory in args,
// where the command takes one and is given it, is --roost by another way: it goes before the variable too, and the two may
// not differ. An empty variable names none, so that a shell may clear it.
func RoostSettings(env config.Env, flags []config.Flag, set map[string]string, args []string) (config.Effective, error) {
	if len(args) > 0 {
		if flag, ok := set[RoostFlag.Name]; ok && !sameDir(flag, args[0]) {
			return nil, exit.Usagef("DIR and --roost name different directories: give one")
		}
		set = maps.Clone(set)
		set[RoostFlag.Name] = args[0]
	}
	eff, err := env.Settings(flags, set)
	if v := eff[RoostFlag.Name]; err == nil && v.From == "env" && v.Val == "" {
		eff[RoostFlag.Name] = config.Value{Val: RoostFlag.Default, From: "default"}
	}
	return eff, err
}

// sameDir says whether a and b are one directory, however each is written: by its path, or a link to it.
func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true // a directory that is not there too, which is refused by its own name
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// RoostExit is err, a roost's own, as a command's exit: a directory the caller must fix is a usage error, and anything else
// is a refusal of the roost.
func RoostExit(err error) error {
	kind := exit.Policy
	switch {
	case err == nil:
		return nil
	case errors.Is(err, roostdir.ErrNoDir), errors.Is(err, roostdir.ErrNotEmpty), errors.Is(err, roostdir.ErrMake):
		kind = exit.Usage
	}
	return &exit.Error{Kind: kind, Err: errors.New(strings.TrimPrefix(err.Error(), "roost: "))}
}
