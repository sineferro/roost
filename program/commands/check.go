// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

const checkLong = `Check the data of the roost at DIR, the working directory by default: roost.yaml, every family over its
baseline, every platform tree for each of its bundles, each sanitizer rule file against base and each family's
against the files there, each machine, each device, each rack, hall and plant against what it names, each SNMP
table, each tool file and the source directories it names, which are walked but never built or run, and each
scenario's own shape. Of a sanitized capture only capture.json is read, for the sanitizer's stamp.
--roost or {env}ROOST may name the roost in place of DIR.

A roost that passes is named first on standard output, as "roost data sha256:<hex>": the SHA-256 of its tracked content.
The line after it says what was not checked: whether a node can be modelled from each start, and whether the operator's
API takes each scenario's operator steps; and, where the roost has any, whether the simulator serves the cipher suite of each
scenario's IPMI commands and can play each emulation recipe. tyto roost check checks those too. A line for each thing that is
allowed and is probably a mistake follows, as a controller's set that no bundle selects, or a scenario that no machine can run.`

var checkFlags = []config.Flag{RoostFlag}

// Check is roost check: what can be checked of a roost with no node to model.
func Check() cli.Tool {
	return cli.Tool{Use: "check [DIR]", Short: "Check a roost's data", Long: checkLong, Exits: RoostExits(),
		Flags: checkFlags, Args: 1,
		Run: func(_ context.Context, env config.Env, set map[string]string, args []string) error {
			eff, err := RoostSettings(env, checkFlags, set, args)
			if err != nil {
				return err
			}
			lines, err := checked(eff["roost"].Val)
			if err != nil {
				return RoostExit(err)
			}
			if _, err := fmt.Fprintln(env.Stdout, strings.Join(lines, "\n")); err != nil {
				return &exit.Error{Kind: exit.Internal, Err: err}
			}
			return nil
		}}
}

// checked is what the check of the roost at dir prints.
func checked(dir string) ([]string, error) {
	r, err := roostdir.Open(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	c, err := r.Checked()
	if err != nil {
		return nil, err
	}
	digest, err := roostdir.DigestOf(dir)
	if err != nil {
		return nil, err
	}
	steps := 0
	if err := c.EachAct(func(scenariofile.StepAct) error { steps++; return nil }); err != nil {
		return nil, err
	}
	return append([]string{"roost data " + digest, unchecked(c, steps)}, c.Notices()...), nil
}

// unchecked is the line of what of c the check left to a simulator, steps the operator steps of its scenarios. Commands over
// IPMI and recipes are named only where the roost has them.
func unchecked(c *roostdir.Checked, steps int) string {
	commands, recipes := 0, 0
	_ = c.EachIPMI(func(string, string, *scenariofile.IPMI) error { commands++; return nil })
	_ = c.EachRecipe(func(string, string, string, *platform.Recipe) error { recipes++; return nil })
	left := []string{fmt.Sprintf("whether a node can be modelled from each start (%d)", len(c.Starts())+len(c.Entries())),
		fmt.Sprintf("each operator step against the operator's API (%d)", steps)}
	if commands > 0 {
		left = append(left, fmt.Sprintf("the cipher suite of each IPMI command (%d)", commands))
	}
	if recipes > 0 {
		left = append(left, fmt.Sprintf("the parts of each emulation recipe (%d)", recipes))
	}
	last := len(left) - 1
	return "not checked: " + strings.Join(left[:last], ", ") + ", and " + left[last] + ": tyto roost check does"
}
