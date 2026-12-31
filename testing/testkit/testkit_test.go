// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const child = "TYTO_TEST_ISOLATED_CHILD"

// TestMain is the child too: it runs Isolated and prints the variables left.
func TestMain(m *testing.M) {
	if os.Getenv(child) != "" {
		os.Exit(Isolated(func() int {
			for _, kv := range os.Environ() {
				os.Stdout.WriteString(kv + "\n")
			}
			return 0
		}))
	}
	os.Exit(m.Run())
}

// What a developer's own environment holds must not reach a test: a roost of theirs, a home, a repository or a git
// configuration. What the test lanes set does, and so does what is nobody's.
func TestIsolated(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	Must(t, err)
	cmd := exec.Command(os.Args[0])
	kept := []string{child + "=1", "TYTO_TEST_KEPT=y", "ROOST_TEST_KEPT=y", "OTHER=z", "TMPDIR=" + tmp}
	cmd.Env = append([]string{"TYTO_ROOST=x", "TYTO_USER=u", "TYTO_TESTX=x", "ROOST_ROOST=x", "ROOST_USER=u", "HOME=/nonexistent",
		"XDG_CONFIG_HOME=/nonexistent", "GIT_CONFIG_GLOBAL=x", "GIT_CONFIG_SYSTEM=x", "GIT_CEILING_DIRECTORIES=x", "GIT_DIR=x",
		"GIT_WORK_TREE=x", "GIT_INDEX_FILE=x", "GIT_COMMON_DIR=x", "GIT_NAMESPACE=x", "GIT_CONFIG_PARAMETERS=x",
		"GIT_CONFIG_COUNT=1", "LC_ALL=x"}, kept...)
	out, err := cmd.Output()
	Must(t, err)
	got := strings.Fields(string(out))
	i := slices.IndexFunc(got, func(kv string) bool { return strings.HasPrefix(kv, "HOME=") })
	if i < 0 {
		t.Fatalf("the child has no home: %q", got)
	}
	home := strings.TrimPrefix(got[i], "HOME=")
	if filepath.Dir(home) != tmp {
		t.Errorf("the home %q is not one made under %s", home, tmp)
	}
	want := append([]string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CEILING_DIRECTORIES=" + tmp, "LC_ALL=C"}, kept...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the child's environment is %q, want %q", got, want)
	}
	if _, err := os.Lstat(home); !os.IsNotExist(err) {
		t.Errorf("the home is left behind: %v", err)
	}
}
