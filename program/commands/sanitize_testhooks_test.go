// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package commands_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/libhootl/redfish/redfishtest"
	"github.com/sineferro/roost/program/commands"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/testkit"
)

// sanitizeLines are the command lines of the two sanitize commands, each writing its output, its report and an identity map
// into the directory of its own that it is given by.
func sanitizeLines(t *testing.T) map[string][]string {
	t.Helper()
	taken := filepath.Join(t.TempDir(), "taken")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	_, err := fixtures.Build(redfishtest.Path(redfishtest.Rackmount), taken, fixtures.LocalTrace, 1, now, nil)
	testkit.Must(t, err)
	lines := map[string][]string{}
	for name, args := range map[string][]string{
		"capture sanitize": {"--in", filepath.Join(taken, "capture"), "--out"},
		"record sanitize":  {"--trace", filepath.Join(taken, "trace"), "--trace-out"},
	} {
		dir := t.TempDir()
		lines[dir] = slices.Concat(strings.Fields(name), args, []string{filepath.Join(dir, "out"),
			"--emit-map", filepath.Join(dir, "map")})
	}
	return lines
}

// entries are the names in dir.
func entries(t *testing.T, dir string) (names []string) {
	t.Helper()
	es, err := os.ReadDir(dir)
	testkit.Must(t, err)
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestSanitizeStoppedBySignal(t *testing.T) {
	for dir, line := range sanitizeLines(t) {
		t.Run(strings.Join(line[:2], " ")+" takes back all it wrote", func(t *testing.T) {
			t.Cleanup(func() { commands.OnStoppable(nil); sanitize.OnStep(nil) })
			var run context.Context
			commands.OnStoppable(func(ctx context.Context) func() { run = ctx; return func() {} })
			var written []string
			sanitize.OnStep(func(step, _ string) {
				if step != "reported" {
					return
				}
				written = entries(t, dir)
				if run == nil {
					t.Error("no signal stops the run")
					return
				}
				testkit.Must(t, syscall.Kill(syscall.Getpid(), syscall.SIGINT))
				<-run.Done()
			})
			var stdout, stderr bytes.Buffer
			code := Run(t.Context(), line, nil, nil, &stdout, &stderr)
			if want := []string{"map", "out", "out.sanitize-report.json"}; !slices.Equal(written, want) {
				t.Fatalf("at the signal the run had written %q, want %q (stderr %q)", written, want, stderr.String())
			}
			if code != 2 || !strings.Contains(stderr.String(), "the run was stopped: ") {
				t.Errorf("exit %d, stderr %q; want 2 and the stop", code, stderr.String())
			}
			if left := entries(t, dir); len(left) != 0 {
				t.Errorf("the stopped run left %q", left)
			}
		})
	}
}

// heldLine carries the command line of a run in a child process, one argument to a line.
const heldLine = "ROOST_TEST_HELD_LINE"

// TestHeldRun is the child of TestSecondSignal: a run that says when it has written its output, and when a first signal has
// reached it, and goes on only once its standard input ends.
func TestHeldRun(t *testing.T) {
	line, ok := os.LookupEnv(heldLine)
	if !ok {
		t.Skip("run by TestSecondSignal, in a process of its own")
	}
	commands.OnStoppable(func(context.Context) func() { return func() { fmt.Println("stopped") } })
	sanitize.OnStep(func(step, _ string) {
		if step == "reported" {
			fmt.Println("written")
			_, _ = io.Copy(io.Discard, os.Stdin)
		}
	})
	Run(t.Context(), strings.Split(line, "\n"), nil, nil, io.Discard, io.Discard)
}

// The signal is SIGTERM, since a shell may start the tests with SIGINT ignored, and a child inherits that.
func TestSecondSignal(t *testing.T) {
	for _, line := range sanitizeLines(t) {
		t.Run(strings.Join(line[:2], " ")+" ends at the second", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHeldRun$")
			child.Env = append(os.Environ(), heldLine+"="+strings.Join(line, "\n"), "TMPDIR="+t.TempDir(),
				"GOCOVERDIR="+t.TempDir())
			_, err := child.StdinPipe()
			testkit.Must(t, err)
			out, err := child.StdoutPipe()
			testkit.Must(t, err)
			testkit.Must(t, child.Start())
			said := bufio.NewScanner(out)
			for _, want := range []string{"written", "stopped"} {
				if !said.Scan() || said.Text() != want {
					cancel()
					t.Fatalf("the child said %q, want %q (%v)", said.Text(), want, child.Wait())
				}
				testkit.Must(t, child.Process.Signal(syscall.SIGTERM))
			}
			var ended *exec.ExitError
			if err := child.Wait(); !errors.As(err, &ended) ||
				ended.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
				t.Errorf("the child ended with %v, want by the second signal", err)
			}
		})
	}
}
