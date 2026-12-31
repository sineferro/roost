// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"

	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
)

var captureFillFlags = []config.Flag{
	{Name: "in", Help: "a sanitized capture directory or directory of IPMI dumps or of in-band output; required"},
	{Name: "map", Help: "its map; default: <name of --in>.sanitize-map.jsonl beside it"},
	{Name: "values", Help: "a YAML file with the values of variables of the map; required but with --print-variables"},
	{Name: "out", Help: "the output, a new path; required but with --print-variables"},
	{Name: "key", Help: "a file of 32 random bytes, private to its owner, outside any git work tree, from which " +
		"the variables that --values leaves out are drawn anew; without it they stay"},
	{Name: "print-variables", Default: "false", Kind: config.Bool, Help: "write the variables and what each is now as a file " +
		"for --values, and nothing else"},
}

func captureFill(ctx context.Context, env config.Env, set map[string]string) error {
	eff, err := env.Settings(captureFillFlags, set)
	if err != nil {
		return badSettings(env.Program.Words("{program} capture fill"))
	}
	str := func(name string) string { return eff[name].Val }
	if str("print-variables") == "true" {
		err = sanitize.VariablesOf(str("in"), str("map"), env.Stdout)
	} else {
		err = sanitize.Fill(ctx, sanitize.Filling{In: str("in"), Map: str("map"), Values: str("values"), Out: str("out"),
			Key: str("key")})
	}
	if errors.Is(err, sanitize.ErrNoInput) {
		return exit.Usagef("--in is required")
	}
	return err
}
