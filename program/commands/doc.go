// SPDX-License-Identifier: BSD-3-Clause

// Package commands is the commands of the roost program: capture and record with their children, init, check and pci. A command
// reads its flags, the terminal and the signals, and leaves the work to the package of its tool. None of
// them needs a simulator, so a program that has one, as tyto does, can take these into its command line beside its own.
package commands

import "github.com/sineferro/roost/program/cli"

// Tools are the commands of the tools that make and check captures and traces.
func Tools() []cli.Tool { return []cli.Tool{captureTool(), recordTool()} }
