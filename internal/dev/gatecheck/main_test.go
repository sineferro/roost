// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// line is a go test -json event of a package of the module, and of a test of it unless that is empty.
func line(action, dir, test, output string) string {
	return fmt.Sprintf(`{"Action":%q,"Package":%q,"Test":%q,"Output":%q}`+"\n", action, strings.TrimSuffix(module+"/"+dir, "/"),
		test, output)
}

// did is a run of the test in the package at dir that ended so.
func did(end, dir, test string) string { return line("run", dir, test, "") + line(end, dir, test, "") }

func gate(t *testing.T, gates, in string, args ...string) (int, string, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gates.txt")
	if err := os.WriteFile(p, []byte(gates), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs strings.Builder
	code := run(append(args, p), strings.NewReader(in), &out, &errs)
	return code, out.String(), errs.String()
}

func TestJudge(t *testing.T) {
	const (
		gates     = "# a comment\n\nGCX . ./a/b: T-GCX-001\n"
		twice     = "ran more than once"
		elsewhere = "ran in " + module + "/"
		unnamed   = ", which its suite does not name"
	)
	for name, c := range map[string]struct{ in, why string }{
		"passed":                     {did("pass", "a/b", "X/T-GCX-001"), ""},
		"passed in the root package": {did("pass", "", "X/T-GCX-001"), ""},
		"passed below another":       {did("pass", "a/b", "X/sub/T-GCX-001") + did("pass", "a/b", "X/sub/T-GCX-001/y"), ""},
		"in no run":                  {did("pass", "a/b", "X/T-GCX-0011") + did("pass", "a/b", "X"), "did not run"},
		"cut off":                    {line("run", "a/b", "X/T-GCX-001", ""), "failed"},
		"failed":                     {did("fail", "a/b", "X/T-GCX-001"), "failed"},
		"skipped":                    {did("skip", "a/b", "X/T-GCX-001"), "skipped"},
		"a subtest of it skipped":    {did("skip", "a/b", "X/T-GCX-001/y") + did("pass", "a/b", "X/T-GCX-001"), "skipped"},
		"twice in a test":            {did("pass", "a/b", "X/T-GCX-001") + did("pass", "a/b", "X/T-GCX-001#01"), twice},
		"in two of the packages":     {did("pass", "a/b", "X/T-GCX-001") + did("pass", "", "X/T-GCX-001"), twice},
		"in two runs":                {strings.Repeat(did("pass", "a/b", "X/T-GCX-001"), 2), twice},
		"in a package below its own": {did("pass", "a/b/c", "X/T-GCX-001"), elsewhere + "a/b/c" + unnamed},
		"in a package above its own": {did("pass", "a", "X/T-GCX-001"), elsewhere + "a" + unnamed},
	} {
		t.Run(name, func(t *testing.T) {
			wantCode, want := 0, "gatecheck: 1 of 1 gate cases passed\n"
			if c.why != "" {
				wantCode, want = 1, "T-GCX-001\t"+c.why+"\ngatecheck: 0 of 1 gate cases passed\n"
			}
			if code, out, errs := gate(t, gates, c.in); code != wantCode || out != want || errs != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d and %q", code, out, errs, wantCode, want)
			}
		})
	}
	if code, _, errs := gate(t, gates, "ok  \tpkg\n"); code != 1 || errs != "gatecheck: the input is not go test -json\n" {
		t.Errorf("a run that is no JSON: exit %d, stderr %q", code, errs)
	}
}

func TestPrint(t *testing.T) {
	failed := line("run", "a", "X", "") + line("output", "a", "X", "x_test.go:1: no\n") + line("fail", "a", "X", "") +
		line("output", "a", "", "FAIL\ta\n") + line("fail", "a", "", "")
	for name, c := range map[string]struct {
		args      []string
		in        string
		code      int
		out, errs string
	}{
		"a run's results, and no case":  {[]string{"-print"}, failed, 0, "x_test.go:1: no\nFAIL\ta\n", ""},
		"a run that is no JSON":         {[]string{"-print"}, "ok  \tpkg\n", 1, "", notJSON + "\n"},
		"with a gates file it is usage": {[]string{"-print", "gates.txt"}, failed, 2, "", ""},
		"with a suite it is usage":      {[]string{"-print", "-suite", "GCX"}, failed, 2, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errs strings.Builder
			code := run(c.args, strings.NewReader(c.in), &out, &errs)
			if code != c.code || out.String() != c.out || c.code != 2 && errs.String() != c.errs {
				t.Errorf("exit %d, stdout %q, stderr %q; want %d, %q and %q", code, out.String(), errs.String(), c.code, c.out,
					c.errs)
			}
		})
	}
}

func TestSuites(t *testing.T) {
	const gates = "GCX ./b ./a: T-GCX-001..003, T-GCX-010\nGCY ./a: T-GCY-001\n"
	x := did("pass", "a", "X/T-GCX-001") + did("pass", "a", "X/T-GCX-002") + did("pass", "b", "X/T-GCX-010")
	if code, out, _ := gate(t, gates, x); code != 1 ||
		out != "T-GCX-003\tdid not run\nT-GCY-001\tdid not run\ngatecheck: 3 of 5 gate cases passed\n" {
		t.Errorf("exit %d, stdout %q; want 1 and the two cases that did not run", code, out)
	}
	all := x + did("pass", "b", "X/T-GCX-003") + did("pass", "a", "X/T-GCY-001")
	if code, out, _ := gate(t, gates, all+did("pass", "c", "X/T-GCZ-002")+did("skip", "a", "X/T-GCX-004")); code != 1 ||
		out != "T-GCX-004\tis in no suite\nT-GCZ-002\tis in no suite\ngatecheck: 5 of 5 gate cases passed\n" {
		t.Errorf("exit %d, stdout %q; want 1 and the two cases that no suite lists", code, out)
	}
	one := did("pass", "a", "X/T-GCY-001") + did("pass", "a", "X/T-GCX-004")
	if code, out, _ := gate(t, gates, one, "-suite", "GCY"); code != 0 ||
		out != "gatecheck: 1 of 1 gate cases passed\n" {
		t.Errorf("one suite: exit %d, stdout %q; want 0 and its case alone", code, out)
	}
	if code, out, _ := gate(t, gates, "", "-packages"); code != 0 || out != "./a ./b\n" {
		t.Errorf("-packages: exit %d, stdout %q; want each package once", code, out)
	}
	if code, out, _ := gate(t, gates, "", "-packages", "-suite", "GCY"); code != 0 || out != "./a\n" {
		t.Errorf("-packages of one suite: exit %d, stdout %q", code, out)
	}
}

func TestRefusedGates(t *testing.T) {
	for name, c := range map[string]struct{ gates, why string }{
		"no suite":            {"# none\n", "no such suite, or none at all"},
		"no package":          {"GCX: T-GCX-001\n", `"GCX" names no suite and its packages`},
		"a pattern":           {"GCX a: T-GCX-001\n", `"a" is no package directory`},
		"an unclean package":  {"GCX ./a/../b: T-GCX-001\n", `"./a/../b" is no package directory`},
		"no colon":            {"GCX ./a T-GCX-001\n", `"T-GCX-001" is no package directory`},
		"a case listed twice": {"GCX ./a: T-GCX-001..003\nGCY ./a: T-GCX-002\n", "T-GCX-002 is listed twice"},
		"a reversed range":    {"GCX ./a: T-GCX-003..001\n", `the range "T-GCX-003..001" is reversed`},
		"no case":             {"GCX ./a: x\n", `"x" is no case and no range of them`},
	} {
		if code, _, errs := gate(t, c.gates, ""); code != 2 || !strings.HasSuffix(errs, ": "+c.why+"\n") {
			t.Errorf("%s: exit %d, stderr %q; want 2 and %q", name, code, errs, c.why)
		}
	}
	if code, _, _ := gate(t, "GCX ./a: T-GCX-001\n", "", "-suite", "GCY"); code != 2 {
		t.Errorf("a suite the file has not: exit %d, want 2", code)
	}
}

// A case dropped from the repository's own file would be judged by nothing.
func TestRepoGates(t *testing.T) {
	text, err := os.ReadFile("../../../testing/gates.txt")
	if err != nil {
		t.Fatal(err)
	}
	suites, err := parse(string(text))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, s := range suites {
		got[s.name] = len(s.ids)
	}
	want := map[string]int{"STUB": 29, "CAP": 135, "SAN": 135, "REC": 60, "ROOSTKIT": 54, "MODEL": 32, "IMPORT": 15, "EMUC": 8}
	if !maps.Equal(got, want) {
		t.Errorf("the suites hold %v cases, want %v", got, want)
	}
}

// What go test would print is printed, but for the output of tests that did not fail.
func TestPrintsFailures(t *testing.T) {
	in := `{"ImportPath":"x","Action":"build-output","Output":"a.go:1: undefined\n"}` + "\n" +
		line("run", "a", "TestGood", "") + line("output", "a", "TestGood", "quiet\n") + line("pass", "a", "TestGood", "") +
		line("run", "a", "TestBad", "") + line("output", "a", "TestBad", "    a_test.go:3: why\n") +
		line("fail", "a", "TestBad", "") +
		line("run", "a", "TestCut", "") + line("output", "a", "TestCut", "panic: cut\n") +
		line("output", "a", "", "FAIL\ta\n") + line("fail", "a", "", "") +
		line("output", "b", "", "PASS\n") + line("output", "b", "", "ok  \tb\n") + line("pass", "b", "", "")
	want := "a.go:1: undefined\n    a_test.go:3: why\npanic: cut\nFAIL\ta\nok  \tb\n"
	if _, out, _ := gate(t, "GCX ./a: T-GCX-001\n", in); !strings.HasPrefix(out, want+"T-GCX-001\t") {
		t.Errorf("stdout %q, want it to start %q", out, want)
	}
}
