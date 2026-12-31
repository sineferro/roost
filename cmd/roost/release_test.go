// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"errors"
	"fmt"
	"io/fs"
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
	t.Parallel()
	const stamp = "v0.0.0-0a1b2c3"
	dir := t.TempDir()
	released, hooked := filepath.Join(dir, "released"), filepath.Join(dir, "hooked")
	build := []string{"build", "-ldflags", "-X main.stamped=" + stamp}
	must(t, "go", append(build, "-trimpath", "-o", released, "./cmd/roost")...)
	// It is compiled as the tests are, so that what they have compiled already is not compiled again.
	must(t, "env", append(append([]string{"-u", "CGO_ENABLED", "go"}, build...), "-tags", "testhooks", "-o", hooked,
		"./cmd/roost")...)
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

// Only the untagged pass meets a file that the hooks build leaves out, so scripts/release-mutants.sh has to try the pass on each.
func TestReleaseMutants(t *testing.T) {
	script, err := os.ReadFile(filepath.Join(root, "scripts/release-mutants.sh"))
	testkit.Must(t, err)
	var tried, want []string
	for _, m := range regexp.MustCompile(`(?m)^mutant '[^']*' (\S+)`).FindAllSubmatch(script, -1) {
		tried = append(tried, string(m[1]))
	}
	only := regexp.MustCompile(`(?m)^//go:build .*!testhooks\b`)
	for _, name := range strings.Split(strings.TrimSpace(must(t, "git", "ls-files", "--cached", "--others", "--exclude-standard",
		"--", "*.go", ":!*_test.go")), "\n") {
		src, err := os.ReadFile(filepath.Join(root, name))
		if errors.Is(err, fs.ErrNotExist) { // deleted, and still in the index
			continue
		}
		testkit.Must(t, err)
		if only.Match(src) {
			want = append(want, name)
		}
	}
	slices.Sort(tried)
	slices.Sort(want)
	if tried = slices.Compact(tried); len(want) == 0 || !slices.Equal(tried, want) {
		t.Errorf("the script has mutants of %q, and the release build alone has %q", tried, want)
	}
}

// The release build reads the process environment in three places only: the command, which hands it on as a list,
// internal/atrest, which passes it to git, and internal/record, which passes it to ipmitool. Everything else, libhootl included,
// is given what it reads, so a variable no setting names is never read. And it links no test support.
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
	if want := []string{"cmd/roost", "internal/atrest", "internal/record"}; !slices.Equal(read, want) {
		t.Errorf("the release build reads the environment in %q, want %q", read, want)
	}
}
