// SPDX-License-Identifier: BSD-3-Clause

package config

import "strings"

// Program is the command line program a command runs in: its name, and what begins the variables that it reads. The
// commands of a table name neither: their words say {program}, and {env} where a variable's name begins.
type Program struct {
	Name, Env string
	// Other is what begins the variables of the other program that has these commands, none of which this one reads; empty
	// for a program that has no such other.
	Other string
	// Roost is the command line of the commands of a roost: the program's own name, or its command they are under.
	Roost string
}

// Words is text with the program's own in place of {program}, {roost} and {env}.
func (p Program) Words(text string) string {
	return strings.NewReplacer("{program}", p.Name, "{roost}", p.Roost, "{env}", p.Env).Replace(text)
}

// Flags are flags as the program has them, their variables and their help named.
func (p Program) Flags(flags []Flag) []Flag {
	out := make([]Flag, len(flags))
	for i, f := range flags {
		f.Env, f.Help = p.Words(f.Env), p.Words(f.Help)
		out[i] = f
	}
	return out
}
