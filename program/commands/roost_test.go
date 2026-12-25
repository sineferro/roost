// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
)

// Each roost here is told by what a command says of it: it holds a family that check refuses and a capture that gaps does, each
// of a name that no other has.
func TestWhichRoost(t *testing.T) {
	top := t.TempDir()
	made := func(name string) string {
		dir := filepath.Join(top, name)
		testkit.Must(t, roostdir.Init(dir))
		testkit.Must(t, os.WriteFile(filepath.Join(dir, "families", "of-"+name+".yaml"), []byte("HUNTER2: x\n"), 0o600))
		testkit.Must(t, os.MkdirAll(filepath.Join(dir, "captures", "sanitized", "of-"+name), 0o750))
		return dir
	}
	arg, flag, env, here := made("arg"), made("flag"), made("env"), made("here")
	link := filepath.Join(top, "link")
	testkit.Must(t, os.Symlink(arg, link))
	t.Chdir(here)
	const differ = "DIR and --roost name different directories: give one"
	for _, c := range []struct {
		name    string
		args    []string
		environ []string
		want    string
	}{
		{"the working directory where nothing names one", nil, nil, "of-here"},
		{"the variable before the working directory", nil, []string{"TYTO_ROOST=" + env}, "of-env"},
		{"an empty variable names none", nil, []string{"TYTO_ROOST="}, "of-here"},
		{"the flag before the variable", []string{"--roost", flag}, []string{"TYTO_ROOST=" + env}, "of-flag"},
		{"the argument before the variable", []string{arg}, []string{"TYTO_ROOST=" + env}, "of-arg"},
		{"the argument and the flag, one directory written in two ways", []string{"../arg/", "--roost", arg}, nil, "of-arg"},
		{"the argument and the flag, a directory and a link to it", []string{arg, "--roost", link}, nil, "of-arg"},
		{"the argument and the flag, two directories", []string{arg, "--roost", flag}, nil, differ},
	} {
		for _, command := range []string{"check", "gaps"} {
			if command == "gaps" && len(c.args) > 0 && c.args[0] != "--roost" {
				continue
			}
			t.Run(command+": "+c.name, func(t *testing.T) {
				var out, errs bytes.Buffer
				code := Run(context.Background(), append([]string{"roost", command}, c.args...), c.environ, nil, &out, &errs)
				if (code == 2) != (c.want == differ) || !strings.Contains(out.String()+errs.String(), c.want) {
					t.Errorf("exit %d, stdout %q, stderr %q; want %q, and 2 for two directories alone", code, out.String(),
						errs.String(), c.want)
				}
			})
		}
	}
}
