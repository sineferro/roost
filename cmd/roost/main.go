// SPDX-License-Identifier: BSD-3-Clause

// Command roost captures what a BMC answers, records what a tool asks of one, sanitizes both, makes and checks roosts, and says
// what a capture shows that a roost does not.
package main

import (
	"context"
	"io"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/commands"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/program/version"
)

const usage = "usage: roost capture [flags], roost capture sanitize|verify|tag [flags], roost record [flags], " +
	"roost record sanitize|verify|summarize|ipmi [flags], roost init DIR, roost check [DIR], " +
	"roost scaffold [flags], roost gaps [flags], " +
	"roost pci [flags] LISTING..., roost layout [flags] PLACE, roost plant [flags] NAME, roost version, or roost --version"

// stamped is the version that a build gives with -ldflags -X; see scripts/version.sh.
var stamped string

var program = config.Program{Name: "roost", Env: "ROOST_", Other: "TYTO_", Roost: "roost"}

func tools() []cli.Tool {
	return append(commands.Tools(), commands.Init(), commands.Check(), commands.Scaffold(), commands.Gaps(nil), commands.PCI(),
		commands.Layout(), commands.Plant())
}

// simulators are the commands that only tyto has, by the word that starts one here or after tyto roost.
var simulators = map[string]string{"serve": "tyto serve", "compare": "tyto roost compare", "fw": "tyto fw"}

// meant is what to type for args where they start as a command of tyto's does, and "" for any other.
func meant(args []string) string {
	nested := len(args) > 0 && args[0] == program.Name
	if nested {
		args = args[1:]
	}
	if len(args) == 0 {
		return ""
	}
	if command, ok := simulators[args[0]]; ok {
		return "only the simulator has this command: " + command
	}
	if nested && slices.ContainsFunc(newRoot(nil).Commands(), func(c *cobra.Command) bool { return c.Name() == args[0] }) {
		return "leave out the first word: " + program.Name + " " + args[0]
	}
	return ""
}

func newRoot(environ []string) *cobra.Command { return cli.New(program, usage, tools(), environ) }

func run(ctx context.Context, args, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if command := meant(args); command != "" {
		return exit.Report(stderr, program.Name, exit.Usagef("%s", command))
	}
	return cli.Run(ctx, newRoot(environ), args, stdin, stdout, stderr)
}

func main() {
	version.Set(stamped)
	os.Exit(run(context.Background(), os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
