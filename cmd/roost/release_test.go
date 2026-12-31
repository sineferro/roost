// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/testing/testkit"
)

const module = "github.com/sineferro/roost"

// root is the module's, where the scripts run.
const root = "../.."

// TestMain keeps the go command's own directories, which else follow the home that Isolated moves.
func TestMain(m *testing.M) {
	for _, name := range []string{"GOCACHE", "GOENV", "GOMODCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "go env:", err)
			os.Exit(1)
		}
		os.Setenv(name, strings.TrimSpace(string(out)))
	}
	os.Exit(testkit.Isolated(m.Run))
}

func output(t *testing.T, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func must(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := output(t, name, args...)
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return out
}

// The binary to ship, built as the build workflow builds it, passes the check that the workflow makes of it: its modules
// are listed, and it reports its stamp, in the marker of what it writes too. It holds no hook, and one that does is refused:
// what each package keeps a hook in is reachable from a test build alone.
func TestReleaseBinary(t *testing.T) {
	const stamp = "v0.0.0-0a1b2c3"
	build := func(name string, args ...string) string {
		bin := filepath.Join(t.TempDir(), name)
		must(t, "go", append(append([]string{"build", "-trimpath", "-ldflags", "-X main.stamped=" + stamp, "-o", bin}, args...),
			"./cmd/roost")...)
		return bin
	}
	released, hooked := build("released"), build("hooked", "-tags", "testhooks")
	must(t, "go", "tool", "release", "check", released, stamp)
	must(t, "scripts/check-mark.sh", released)
	if out, err := output(t, "go", "tool", "release", "check", hooked, stamp); err == nil ||
		!strings.Contains(out, "built with the tags testhooks") {
		t.Errorf("the check lets the hooks build pass: %v\n%s", err, out)
	}
	if out, err := output(t, "go", "tool", "release", "check", released, "v0.0.0-3c2b1a0"); err == nil ||
		!strings.Contains(out, "does not hold the version") {
		t.Errorf("the check lets a binary of another stamp pass: %v\n%s", err, out)
	}
	in, with := must(t, "go", "tool", "nm", released), must(t, "go", "tool", "nm", hooked)
	// A release build may hold a function of the same name, so only a data symbol is a variable that can be written.
	variable := func(syms, name string) bool {
		return regexp.MustCompile(`(?m) [BbDdRr] ` + regexp.QuoteMeta(module+name) + `$`).MatchString(syms)
	}
	for _, name := range []string{"/capture.killing", "/internal/record.flushing", "/sanitize.stepping",
		"/internal/trace.granting", "/program/version.overridden", "/format/machinefile.parse",
		"/characterize.stepping", "/characterize.decodeBody", "/start/importer.defaults", "/start/quantity.bound"} {
		if variable(in, name) {
			t.Errorf("the release binary holds the variable %s", name)
		}
		if !variable(with, name) {
			t.Errorf("the hooks build lacks the variable %s, so the probe sees nothing", name)
		}
	}
}

// The release build reads the process environment in two places only: the command, which hands it on as a list, and
// internal/atrest, which passes it to git. Everything else, libhootl included, is given what it reads, so a variable no
// setting names is never read. And it links no test support.
func TestReleaseReadsNoEnvironment(t *testing.T) {
	reads := regexp.MustCompile(`\bos\.(Getenv|LookupEnv|Environ|ExpandEnv|Expand)\(|\bsyscall\.Getenv\(`)
	var read []string
	for _, line := range strings.Split(strings.TrimSpace(must(t, "go", "list", "-deps", "-f",
		"{{.ImportPath}}\t{{.Dir}}{{range .GoFiles}}\t{{.}}{{end}}", "./cmd/roost")), "\n") {
		f := strings.Split(line, "\t")
		if strings.HasPrefix(f[0], module+"/testing/") {
			t.Errorf("the release build links %s", f[0])
		}
		if !strings.HasPrefix(f[0], "github.com/sineferro/") {
			continue
		}
		for _, name := range f[2:] {
			src, err := os.ReadFile(filepath.Join(f[1], name))
			if err != nil {
				t.Fatal(err)
			}
			if reads.Match(src) {
				read = append(read, strings.TrimPrefix(f[0], module+"/"))
			}
		}
	}
	slices.Sort(read)
	if want := []string{"cmd/roost", "internal/atrest"}; !slices.Equal(read, want) {
		t.Errorf("the release build reads the environment in %q, want %q", read, want)
	}
}
