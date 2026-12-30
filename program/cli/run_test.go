// SPDX-License-Identifier: BSD-3-Clause

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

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
