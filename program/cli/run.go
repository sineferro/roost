// SPDX-License-Identifier: BSD-3-Clause

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/program/version"
	"github.com/sineferro/roost/yamlfile"
)

// Run runs the command tree at root with args and on the given streams, and returns the process exit code. A command that
// serves or records stops as it does on a signal when ctx ends.
func Run(ctx context.Context, root *cobra.Command, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// A completion request's parse errors repeat what was typed, which may be a secret; Cobra writes them to the
	// process's standard error itself.
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			return int(exit.Internal)
		}
		saved := os.Stderr
		os.Stderr, stderr = null, io.Discard
		defer func() {
			os.Stderr = saved
			null.Close()
		}()
	}
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(ctx)
	// Cobra's own errors at the root, for a word that names no command, are untyped.
	if e := (*exit.Error)(nil); err != nil && cmd == root && !errors.As(err, &e) {
		err = report(root, noCommand(root))
	}
	return exit.Code(err)
}

// noCommand refuses a word that names no command, and does not repeat it: it may be a secret.
func noCommand(root *cobra.Command) error {
	return exit.Usagef("there is no such command: see %s --help", root.Name())
}

// New is program's command tree, of tools, run with the environment environ lists. usage is the line that the bare
// program's help opens with.
func New(program config.Program, usage string, tools []Tool, environ []string) *cobra.Command {
	root := &cobra.Command{
		Use:               program.Name,
		Long:              usage,
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		// Cobra's own --version would answer whatever follows it; --version prints the versions alone, and only the bare
		// program prints help: a --, or --version set false, is a usage error.
		RunE: func(cmd *cobra.Command, args []string) error {
			if v, _ := cmd.Flags().GetBool("version"); v && len(args) == 0 {
				return printVersions(cmd, program)
			}
			if len(args) > 0 || cmd.ArgsLenAtDash() >= 0 || cmd.Flags().Changed("version") {
				return report(cmd, malformed(cmd, nil))
			}
			return cmd.Help()
		},
	}
	root.Flags().Bool("version", false, "print the version of this build, then the format it reads")
	root.SetHelpCommand(helpCommand(root))
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error { return report(cmd, malformed(cmd, err)) })
	for _, t := range tools {
		root.AddCommand(t.command(program, environ))
	}
	root.AddCommand(completionCommand(), versionCommand(program))
	return root
}

// versionCommand prints what --version does, for those who look for it among the commands.
func versionCommand(program config.Program) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of this build",
		Long:  "Print the version of this build, then the format it reads, as --version does.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return report(cmd, malformed(cmd, nil))
			}
			return printVersions(cmd, program)
		},
	}
}

func printVersions(cmd *cobra.Command, program config.Program) error {
	if _, err := fmt.Fprint(cmd.OutOrStdout(), versions()); err != nil {
		failed := &exit.Error{Kind: exit.Internal, Err: err}
		exit.Report(cmd.ErrOrStderr(), program.Name, failed)
		return failed
	}
	return nil
}

// versions is what --version prints: the build's version on the first line, which scripts read, then a line for each thing
// it holds that has a version of its own.
func versions() string {
	out := version.String() + "\n"
	if roost := version.Roost(); roost != "" {
		out += "roost " + roost + "\n"
	}
	return out + "format " + yamlfile.APIVersion + "\n"
}

// helpCommand is Cobra's, but a topic that names no command is a usage error.
func helpCommand(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		Long: "Help provides help for any command in the application.\n" +
			"Simply type " + root.Name() + " help [path to command] for full details.",
		ValidArgsFunction: func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			cmd, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			var verbs []string
			for _, c := range cmd.Commands() {
				if c.IsAvailableCommand() && strings.HasPrefix(c.Name(), toComplete) {
					verbs = append(verbs, c.Name()+"\t"+c.Short)
				}
			}
			return verbs, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(help *cobra.Command, args []string) error {
			cmd, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 {
				return report(help, noCommand(root))
			}
			cmd.InitDefaultHelpFlag()
			return cmd.Help()
		},
	}
}

// completionCommand is Cobra's completion for the unix shells alone.
func completionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion",
		Short: "Generate the autocompletion script for bash, zsh or fish",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return report(cmd, malformed(cmd, nil))
			}
			return cmd.Help()
		},
	}
	for _, sh := range []struct {
		name string
		gen  func(root *cobra.Command, w io.Writer) error
	}{
		{"bash", func(root *cobra.Command, w io.Writer) error { return root.GenBashCompletionV2(w, true) }},
		{"zsh", func(root *cobra.Command, w io.Writer) error { return root.GenZshCompletion(w) }},
		{"fish", func(root *cobra.Command, w io.Writer) error { return root.GenFishCompletion(w, true) }},
	} {
		cmd.AddCommand(&cobra.Command{
			Use:   sh.name,
			Short: "Generate the autocompletion script for " + sh.name,
			RunE: func(cmd *cobra.Command, args []string) error {
				if len(args) > 0 {
					return report(cmd, malformed(cmd, nil))
				}
				return sh.gen(cmd.Root(), cmd.OutOrStdout())
			},
		})
	}
	return cmd
}
