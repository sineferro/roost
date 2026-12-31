// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sineferro/roost/program/exit"
)

func TestSettings(t *testing.T) {
	flags := []Flag{{Name: "out", Default: "def-out"}, {Name: "mode"}, {Name: "token", Env: "TYTO_TOKEN", Secret: true},
		{Name: "config", Where: Alone}, {Name: "retries", Where: Config}}
	t.Run("the table's defaults fill what nothing sets, and a flag read alone is no setting", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "c.yaml")
		if err := os.WriteFile(file, []byte("config: file.yaml\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		e, err := Settings(flags, map[string]string{"mode": "flag-mode", "config": file}, envOf("TYTO_TOKEN", "t"))
		if err == nil {
			t.Fatalf("config in the file: accepted as %v", e)
		}
		if err := os.WriteFile(file, []byte("# nothing\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		e, err = Settings(flags, map[string]string{"mode": "flag-mode", "config": file}, envOf("TYTO_TOKEN", "t",
			"TYTO_CONFIG", "env.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		want := Effective{"out": {Val: "def-out", From: "default"}, "mode": {Val: "flag-mode", From: "flag"},
			"token": {Val: "t", From: "env", Secret: true}}
		if len(e) != len(want) || e["out"] != want["out"] || e["mode"] != want["mode"] || e["token"] != want["token"] {
			t.Errorf("Settings = %v, want %v", e, want)
		}
	})
	t.Run("a secret or an unknown flag given is a usage error", func(t *testing.T) {
		for name, set := range map[string]map[string]string{"a secret": {"token": "t"}, "an unknown flag": {"bogus": "x"},
			"a setting of the file alone": {"retries": "3"}} {
			_, err := Settings(flags, set, nil)
			wantUsage(t, name, err)
		}
	})
}

// An environment is read by the program's own names alone: a caller that names no prefix has no variable read as its own.
func TestEnvSettings(t *testing.T) {
	flags := []Flag{{Name: "password", Env: "{env}PASSWORD", Secret: true}}
	var asked []string
	env := Env{Program: Program{Name: "nest"}, Getenv: func(name string) (string, bool) {
		asked = append(asked, name)
		return "p", true
	}}
	if e, err := env.Settings(flags, nil); exit.Code(err) != int(exit.Internal) || len(asked) != 0 {
		t.Errorf("no prefix: Settings = %v, %v with %q read, want it refused as internal and nothing read", e, err, asked)
	}
	env.Program.Env = "NEST_"
	if e, err := env.Settings(flags, nil); err != nil || e["password"].Val != "p" ||
		!slices.Equal(asked, []string{"NEST_PASSWORD"}) {
		t.Errorf("a prefix: Settings = %v, %v with %q read, want NEST_PASSWORD's value", e, err, asked)
	}
	if e, err := (Env{}).Settings(flags, nil); err != nil || len(e) != 0 {
		t.Errorf("no environment: Settings = %v, %v, want nothing set", e, err)
	}
}

// Two programs have the same commands, each with variables of its own: one that reads nothing of a setting which the other's
// variable gives says so once, and names no value.
func TestOtherProgramsVariable(t *testing.T) {
	flags := []Flag{{Name: "key", Env: "{env}KEY"}, {Name: "roost", Env: "{env}ROOST", Default: "."},
		{Name: "password", Env: "{env}PASSWORD", Secret: true}, {Name: "out"}, {Name: "config", Where: Alone}}
	file := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(file, []byte("key: k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const keyLine = "nest: warning: no effect from BIRD_KEY: nest reads NEST_KEY\n"
	for _, c := range []struct {
		name    string
		environ []string
		set     map[string]string
		want    string
	}{
		{"one", []string{"BIRD_KEY", "HUNTER2"}, nil, keyLine},
		{"its own is set, and empty", []string{"BIRD_KEY", "HUNTER2", "NEST_KEY", ""}, nil, keyLine},
		{"several, a credential and one with a default among them",
			[]string{"BIRD_KEY", "HUNTER2", "BIRD_ROOST", "HUNTER2", "BIRD_PASSWORD", "HUNTER2"}, nil,
			"nest: warning: no effect from BIRD_KEY, BIRD_ROOST, BIRD_PASSWORD: " +
				"nest reads NEST_KEY, NEST_ROOST, NEST_PASSWORD\n"},
		{"its own is set too", []string{"BIRD_KEY", "HUNTER2", "NEST_KEY", "k"}, nil, ""},
		{"the flag gives it", []string{"BIRD_KEY", "HUNTER2"}, map[string]string{"key": "k"}, ""},
		{"the file gives it", []string{"BIRD_KEY", "HUNTER2"}, map[string]string{"config": file}, ""},
		{"an empty one", []string{"BIRD_KEY", ""}, nil, ""},
		{"one of no setting here", []string{"BIRD_OUT", "HUNTER2", "BIRD_ELSE", "HUNTER2"}, nil, ""},
	} {
		var stderr bytes.Buffer
		env := Env{Program: Program{Name: "nest", Env: "NEST_", Other: "BIRD_"}, Stderr: &stderr, Getenv: envOf(c.environ...)}
		if _, err := env.Settings(flags, c.set); err != nil || stderr.String() != c.want {
			t.Errorf("%s: %v, stderr %q; want %q", c.name, err, stderr.String(), c.want)
		}
	}
}
