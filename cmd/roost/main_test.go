// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/testing/testkit"
)

// ran is the exit code of roost run with args and no environment, and what it wrote.
func ran(args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	code = run(context.Background(), args, nil, nil, &out, &errs)
	return code, out.String(), errs.String()
}

// passed is what a check prints of a roost that passes with these numbers of starts and operator steps, notices aside.
func passed(starts, steps int) string {
	return "roost data sha256:<hex>\nnot checked: whether a node can be modelled from each start (" + strconv.Itoa(starts) +
		"), and each operator step against the operator's API (" + strconv.Itoa(steps) + "): tyto roost check does\n"
}

var digest = regexp.MustCompile(`sha256:[0-9a-f]{64}\b`)

// undated is out with each digest as the guides show one.
func undated(out string) string { return digest.ReplaceAllString(out, "sha256:<hex>") }

func TestCheck(t *testing.T) {
	const scenario = "apiVersion: roost/v1\nkind: Scenario\nsteps:\n  - operator: {act: "
	const rules = "apiVersion: roost/v1\nkind: SanitizerRules\nrevision: 1\nproperties:\n  - {property: "
	for _, c := range []struct {
		name, file, body string
		code             int
		stdout, stderr   string
	}{
		{"a roost with nothing in it", "", "", 0, passed(0, 0), ""},
		{"an operator step is counted, and not judged", "scenarios/s.yaml",
			scenario + "no-such-act, body: {}}\n", 0, passed(0, 1), ""},
		{"commands over IPMI are counted, a wait's too", "scenarios/s.yaml", "apiVersion: roost/v1\nkind: Scenario\n" +
			"needs: [ipmi]\nsteps:\n  - ipmi: {login: admin, suite: 4, netFn: 6, command: 1}\n" +
			"  - wait: {polls: 1, ipmi: {login: admin, netFn: 6, command: 1}, expect: {code: 0}}\n", 0,
			"roost data sha256:<hex>\nnot checked: whether a node can be modelled from each start (0), each operator step " +
				"against the operator's API (0), and the cipher suite of each IPMI command (2): tyto roost check does\n", ""},
		{"a notice follows", "sanitizer/site.yaml", rules + "SerialNumber, action: replace, class: name}\n", 0,
			passed(0, 0) + "sanitizer/site.yaml holds a rule that base also gives\n", ""},
		{"a directory misspelled is a notice", "scenario/s.yaml", "HUNTER2: x\n", 0,
			passed(0, 0) + "scenario is no directory that a roost has, so nothing in it was checked\n", ""},
		{"a file refused is named", "families/plain.yaml", "HUNTER2: x\n", 4, "",
			"roost check: profile: family plain.yaml has an unknown version: /apiVersion: left out, where roost/v1 is read\n"},
		{"a scenario out of form", "scenarios/s.yaml", scenario + "machine-button-hold, HUNTER2: x}\n", 4, "",
			"roost check: scenarios/s.yaml has an unknown field: line 4: /steps/0/operator/HUNTER2: " +
				"the keys here are act, body, expect; a later release may read more\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "r")
			if code, stdout, stderr := ran("init", dir); code != 0 || stdout != "" || stderr != "" {
				t.Fatalf("roost init: exit %d, stdout %q, stderr %q; want 0 and nothing", code, stdout, stderr)
			}
			if c.file != "" {
				path := filepath.Join(dir, c.file)
				testkit.Must(t, os.MkdirAll(filepath.Dir(path), 0o750))
				testkit.Must(t, os.WriteFile(path, []byte(c.body), 0o600))
			}
			if code, stdout, stderr := ran("check", dir); code != c.code || undated(stdout) != c.stdout || stderr != c.stderr {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d, %q and %q", code, stdout, stderr, c.code, c.stdout, c.stderr)
			}
		})
	}
	t.Run("recipes are counted, and their parts not judged", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "r")
		testkit.Must(t, os.CopyFS(dir, os.DirFS("../../testing/roost")))
		file := filepath.Join(dir, "platforms/levels/emulation/bmc.yaml")
		testkit.Must(t, os.MkdirAll(filepath.Dir(file), 0o750))
		testkit.Must(t, os.WriteFile(file, []byte("apiVersion: roost/v1\nkind: Emulation\nrecipes:\n  - machine: {type: m}\n"+
			"    storage: [{as: flash, size: 1MiB}]\n    network: [{port: eth0, serves: true}]\n"+
			"    i2c: [{bus: b, address: 0x51, kind: clock, chip: a-chip-to-come}]\n"), 0o600))
		const want = ", and the parts of each emulation recipe (1): tyto roost check does\n"
		if code, stdout, stderr := ran("check", dir); code != 0 || !strings.Contains(stdout, want) {
			t.Errorf("exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, want)
		}
	})
	t.Run("the working directory where none is named", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if code, _, stderr := ran("check"); code != 4 || stderr != "roost check: roost.yaml is missing\n" {
			t.Errorf("no roost: exit %d, stderr %q; want 4 and the marker missing", code, stderr)
		}
		if code, _, _ := ran("init", dir); code != 0 {
			t.Fatal("roost init failed")
		}
		if code, stdout, stderr := ran("check"); code != 0 || undated(stdout) != passed(0, 0) {
			t.Errorf("a roost: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, passed(0, 0))
		}
	})
	t.Run("a directory that is not there, and two of them, are usage errors", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "HUNTER2")
		for want, args := range map[string][]string{
			"roost check: the directory is not there, or is not a directory\n":                     {missing},
			"roost check: a flag or an argument is unknown or malformed: see roost check --help\n": {"a", "b"},
		} {
			if code, stdout, stderr := ran(append([]string{"check"}, args...)...); code != 2 || stdout != "" || stderr != want {
				t.Errorf("exit %d, stdout %q, stderr %q; want 2 and %q", code, stdout, stderr, want)
			}
		}
	})
}

// A shell set up for tyto has its TYTO_ variables: each command that reads the same setting says that roost does not take them.
func TestTytosVariables(t *testing.T) {
	const (
		both = "roost: warning: no effect from TYTO_ROOST, TYTO_KEY: roost reads ROOST_ROOST, ROOST_KEY\n"
		one  = "roost: warning: no effect from TYTO_ROOST: roost reads ROOST_ROOST\n"
	)
	environ := []string{"TYTO_KEY=HUNTER2", "TYTO_ROOST=HUNTER2"}
	for path, want := range map[string]string{
		"capture":          both,
		"capture sanitize": both,
		"record sanitize":  both,
		"capture verify":   one,
		"scaffold":         one,
		"gaps":             one,
		"pci":              one,
		"record":           "",
		"check":            one,
	} {
		t.Chdir(t.TempDir())
		var stderr bytes.Buffer
		run(context.Background(), strings.Fields(path), environ, nil, &bytes.Buffer{}, &stderr)
		warned, _, _ := strings.Cut(stderr.String(), "roost "+path+": ")
		if warned != want {
			t.Errorf("%s: warned %q, want %q", path, warned, want)
		}
	}
}

// Who looks for the version among the commands gets what --version prints, and nothing for more words.
func TestVersionCommand(t *testing.T) {
	_, want, _ := ran("--version")
	if code, stdout, stderr := ran("version"); code != 0 || want == "" || stdout != want || stderr != "" {
		t.Errorf("roost version: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, want)
	}
	for _, args := range [][]string{{"version", "x"}, {"version", "--bogus"}, {"version", "--version"}} {
		if code, stdout, stderr := ran(args...); code != 2 || stdout != "" || stderr != usage+"\n" {
			t.Errorf("roost %q: exit %d, stdout %q, stderr %q; want 2 and the usage", args, code, stdout, stderr)
		}
	}
}

// Who knows tyto's commands types some here that are named otherwise, or are tyto's alone: the refusal says what to type.
func TestTytosCommands(t *testing.T) {
	first := func(command string) string { return "roost: leave out the first word: " + command + "\n" }
	tytos := func(command string) string { return "roost: only the simulator has this command: " + command + "\n" }
	for args, want := range map[string]string{
		"roost check":                 first("roost check"),
		"roost capture verify --in x": first("roost capture"),
		"serve":                       tytos("tyto serve"),
		"serve --addr HUNTER2":        tytos("tyto serve"),
		"compare":                     tytos("tyto roost compare"),
		"roost compare HUNTER2":       tytos("tyto roost compare"),
		"fw probe":                    tytos("tyto fw"),
		"roost":                       usage + "\n",
		"roost HUNTER2":               usage + "\n",
		"HUNTER2":                     usage + "\n",
	} {
		if code, stdout, stderr := ran(strings.Fields(args)...); code != 2 || stdout != "" || stderr != want {
			t.Errorf("roost %s: exit %d, stdout %q, stderr %q; want 2 and %q", args, code, stdout, stderr, want)
		}
	}
}

// guided is a command of a guide, a line that starts "$ " with the here-document it reads, and the lines shown under it.
type guided struct {
	command string
	want    []string
}

// commandsOf are the commands of the guide's blocks that start with one, in order.
func commandsOf(guide string) (out []guided) {
	blocks := strings.Split("\n"+guide, "\n```")
	for i := 1; i < len(blocks); i += 2 {
		if !strings.HasPrefix(blocks[i], "\n$ ") {
			continue
		}
		reading := false
		for _, line := range strings.Split(blocks[i], "\n")[1:] {
			command, starts := strings.CutPrefix(line, "$ ")
			switch {
			case reading:
				out[len(out)-1].command += "\n" + line
				reading = line != "EOF"
			case starts:
				out = append(out, guided{command: command})
				reading = strings.HasSuffix(command, "<<'EOF'")
			default:
				out[len(out)-1].want = append(out[len(out)-1].want, line)
			}
		}
	}
	return out
}

// The guide builds a roost from nothing: each of its commands prints what the guide shows, and none fails unseen.
func TestFirstRoostGuide(t *testing.T) {
	guide, err := os.ReadFile("../../docs/guides/first-roost.md")
	testkit.Must(t, err)
	dir := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", "roost"), ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	steps, code := commandsOf(string(guide)), 0
	for _, want := range []string{"families", "machines", "platforms", "sanitizer", "scenarios"} {
		if !bytes.Contains(guide, []byte("\n$ cat > site/"+want+"/")) {
			t.Errorf("the guide writes no file of %s", want)
		}
	}
	for i, s := range steps {
		cmd := exec.Command("sh", "-c", "(exit "+strconv.Itoa(code)+")\n"+s.command)
		cmd.Dir, cmd.Env = dir, []string{"PATH=" + filepath.Join(dir, "bin") + ":" + os.Getenv("PATH"), "LC_ALL=C"}
		out, _ := cmd.CombinedOutput()
		code = cmd.ProcessState.ExitCode()
		if got := strings.TrimSuffix(undated(string(out)), "\n"); got != strings.Join(s.want, "\n") &&
			(len(s.want) != 1 || s.want[0] != "...") {
			t.Fatalf("$ %s\nprinted:\n%s\nand the guide shows:\n%s", s.command, got, strings.Join(s.want, "\n"))
		}
		if code != 0 && (i+1 == len(steps) || steps[i+1].command != "echo $?") {
			t.Fatalf("$ %s\nexited %d, and the guide does not show it", s.command, code)
		}
	}
}
