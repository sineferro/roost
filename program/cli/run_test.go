// SPDX-License-Identifier: BSD-3-Clause

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sineferro/roost/program/config"
)

// What the program's own words refuse says what was wrong and how to get help. It names an unknown flag, and never a word,
// which may be a secret given in the wrong place.
func TestRunRefuses(t *testing.T) {
	const (
		word      = "prog: there is no such command: see prog --help\n"
		malformed = "prog: a flag or an argument is unknown or malformed: see prog --help\n"
		topic     = "prog help: there is no such command: see prog --help\n"
		shell     = "prog completion: a flag or an argument is unknown or malformed: see prog completion --help\n"
	)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"hunter2"}, word},
		{[]string{""}, malformed},
		{[]string{"--version", "hunter2"}, word},
		{[]string{"--", "act"}, malformed},
		{[]string{"--"}, malformed},
		{[]string{"--bogus=hunter2"}, "prog: unknown flag --bogus: see prog --help\n"},
		{[]string{"--Hunter2"}, malformed},
		{[]string{"-hunter2"}, malformed},
		{[]string{"--version=false"}, malformed},
		{[]string{"--version=hunter2"}, malformed},
		{[]string{"help", "hunter2"}, topic},
		{[]string{"help", "act", "hunter2"}, topic},
		{[]string{"completion", "hunter2"}, shell},
		{[]string{"completion", "bash", "hunter2"}, strings.ReplaceAll(shell, "completion", "completion bash")},
		{[]string{"version", "hunter2"}, strings.ReplaceAll(shell, "completion", "version")},
		{[]string{"version", "--bogus"}, "prog version: unknown flag --bogus: see prog version --help\n"},
	} {
		var stdout, stderr bytes.Buffer
		root := New(config.Program{Name: "prog", Env: "PROG_"}, "usage: prog act", []Tool{{Use: "act"}}, nil)
		if code := Run(context.Background(), root, c.args, nil, &stdout, &stderr); code != 2 || stdout.Len() != 0 ||
			stderr.String() != c.want {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want 2 and %q", c.args, code, stdout.String(), stderr.String(), c.want)
		}
	}
}

// The program alone prints its help, which is no refusal.
func TestRunAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := New(config.Program{Name: "prog", Env: "PROG_"}, "usage: prog act", []Tool{{Use: "act"}}, nil)
	if code := Run(context.Background(), root, nil, nil, &stdout, &stderr); code != 0 || stderr.Len() != 0 ||
		!strings.HasPrefix(stdout.String(), "usage: prog act\n") {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and the help", code, stdout.String(), stderr.String())
	}
}

// What a shell asks of the program as somebody types holds what was typed so far, a secret given in the wrong place too:
// no stream repeats it, the process's own standard error included.
func TestCompletionRepeatsNothing(t *testing.T) {
	for _, request := range []string{cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd} {
		for _, typed := range [][]string{{"act", "--bogus=hunter2", ""}, {"hunter2", ""}} {
			own, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
			if err != nil {
				t.Fatal(err)
			}
			saved := os.Stderr
			os.Stderr = own
			var stdout, stderr bytes.Buffer
			root := New(config.Program{Name: "prog", Env: "PROG_"}, "usage: prog act", []Tool{{Use: "act"}}, nil)
			Run(context.Background(), root, append([]string{request}, typed...), nil, &stdout, &stderr)
			restored := os.Stderr == own
			os.Stderr = saved
			written, err := os.ReadFile(own.Name())
			if err = errors.Join(err, own.Close()); err != nil {
				t.Fatal(err)
			}
			if all := stdout.String() + stderr.String() + string(written); strings.Contains(all, "hunter2") || !restored {
				t.Errorf("%s %q: stdout %q, stderr %q, the process's own %q; want nothing typed on any, and its own put back: %v",
					request, typed, stdout.String(), stderr.String(), written, restored)
			}
		}
	}
}

// What the help command offers are the commands that the help itself lists.
func TestCompletionOffersNoHiddenCommand(t *testing.T) {
	root := New(config.Program{Name: "prog", Env: "PROG_"}, "usage: prog act", []Tool{{Use: "act", Short: "Do it"}}, nil)
	root.AddCommand(&cobra.Command{Use: "secret", Hidden: true, Run: func(*cobra.Command, []string) {}})
	var stdout, stderr bytes.Buffer
	args := []string{cobra.ShellCompRequestCmd, "help", ""}
	if code := Run(context.Background(), root, args, nil, &stdout, &stderr); code != 0 ||
		!strings.HasPrefix(stdout.String(), "act\tDo it\n") || strings.Contains(stdout.String(), "secret") {
		t.Errorf("exit %d, stdout %q; want act offered and the hidden command not", code, stdout.String())
	}
}
