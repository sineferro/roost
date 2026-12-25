// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/testkit"
)

// Outputs made with another built-in rule file than this build's are taken, and told of in one line with their number, by each
// tool that reads their reports.
func TestOtherBase(t *testing.T) {
	dir := authortest.Roost(t, "plain", "cap")
	authortest.Capture(t, dir, "plain", "two")
	rule := regexp.MustCompile(`("name": ?"base",\s*"version": ?)(\d+)`)
	shift := func(name string, by int) {
		t.Helper()
		file := filepath.Join(dir, "captures/sanitized", name+".sanitize-report.json")
		data, err := os.ReadFile(file)
		testkit.Must(t, err)
		m := rule.FindSubmatchIndex(data)
		if m == nil {
			t.Fatal("the report names no base")
		}
		n, err := strconv.Atoi(string(data[m[4]:m[5]]))
		testkit.Must(t, err)
		testkit.Must(t, os.WriteFile(file, []byte(string(data[:m[4]])+strconv.Itoa(n+by)+string(data[m[5]:])), 0o600))
	}
	said := func(stderr string) (lines []string) {
		for l := range strings.Lines(stderr) {
			if strings.Contains(l, " base ") {
				lines = append(lines, strings.TrimSpace(l))
			}
		}
		return lines
	}
	one := []string{"capture", "verify", "--in", filepath.Join(dir, "captures/sanitized/cap")}
	all := []string{"roost", "gaps", "--roost", dir}
	scaffold := []string{"roost", "scaffold", "--roost", dir, "--capture", "cap", "--platform", "scaf"}
	for _, c := range []struct {
		name     string
		cap, two int
		args     []string
		code     exit.Kind
		want     string
	}{
		{"the same base", 0, 0, all, exit.Findings, ""},
		{"verify of an older", -1, 0, one, exit.OK, "the output was sanitized with base "},
		{"gaps of an older and one of this", 0, 0, all, exit.Findings, "the output was sanitized with base "},
		{"gaps of two older", 0, -1, all, exit.Findings, "2 outputs were sanitized with an older base than this build's "},
		{"a scaffold of an older", 0, 0, scaffold, exit.OK, "so newer rules have not been applied: sanitize it again from"},
		{"verify of a newer", 2, 0, one, exit.OK, "so this build may look for less than the run did: verify it with a"},
	} {
		shift("cap", c.cap)
		shift("two", c.two)
		code, _, stderr := run(c.args)
		lines := said(stderr)
		if code != int(c.code) || c.want == "" && lines != nil ||
			c.want != "" && (len(lines) != 1 || !strings.Contains(lines[0], c.want)) {
			t.Errorf("%s: exit %d, said %q; want %d and %q", c.name, code, lines, c.code, c.want)
		}
	}
}
