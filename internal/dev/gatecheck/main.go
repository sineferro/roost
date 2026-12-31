// SPDX-License-Identifier: BSD-3-Clause

// Command gatecheck fails unless every test case of a gates file passed.
//
//	go test -json ./... | gatecheck [-suite NAME] GATES-FILE
//	gatecheck -packages [-suite NAME] GATES-FILE
//	go test -json ./... | gatecheck -print
//
// A line of the file is a suite: NAME ./pkg [./pkg...]: ENTRY, ENTRY..., an entry being T-X-001 or the range T-X-001..007,
// and . the root package. A case passes when it ran once, as a Go subtest in a package of its suite, and neither it nor a
// subtest of it failed or was skipped. A case that ran and is in no suite fails too, but with -suite, which judges one suite
// alone. A package's result is printed as go test prints it, with the output of the tests that failed. That a package failed
// for another reason than a case is for go test's own exit code to say. With -packages it prints the suites' packages, for go
// test. With -print it prints the results alone and judges no case.
//
// Exit codes: 0 every case passed; 1 one did not or is in no suite, or the input is not go test -json; 2 usage, or a gates
// file that is not one.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	module  = "github.com/sineferro/roost"
	notJSON = "gatecheck: the input is not go test -json"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gatecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	only := fs.String("suite", "", "only this suite")
	packages := fs.Bool("packages", false, "print the suites' packages")
	results := fs.Bool("print", false, "print the results of the run, and judge no case")
	if fs.Parse(args) != nil {
		return 2
	}
	if *results && fs.NFlag() == 1 && fs.NArg() == 0 {
		if _, err := read(stdin, stdout); err != nil {
			fmt.Fprintln(stderr, notJSON)
			return 1
		}
		return 0
	}
	if *results || fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	text, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, "gatecheck:", err)
		return 2
	}
	suites, err := parse(string(text))
	if *only != "" {
		suites = slices.DeleteFunc(suites, func(s suite) bool { return s.name != *only })
	}
	if err == nil && len(suites) == 0 {
		err = errors.New("no such suite, or none at all")
	}
	if err != nil {
		fmt.Fprintf(stderr, "gatecheck: %s: %v\n", fs.Arg(0), err)
		return 2
	}
	if *packages {
		var dirs []string
		for _, s := range suites {
			dirs = append(dirs, s.dirs...)
		}
		slices.Sort(dirs)
		fmt.Fprintln(stdout, strings.Join(slices.Compact(dirs), " "))
		return 0
	}
	ran, err := read(stdin, stdout)
	if err != nil {
		fmt.Fprintln(stderr, notJSON)
		return 1
	}
	passed, cases, listed := 0, 0, map[string]bool{}
	for _, s := range suites {
		cases += len(s.ids)
		for _, id := range s.ids {
			listed[id] = true
			if why := s.judge(ran[id]); why != "" {
				fmt.Fprintf(stdout, "%s\t%s\n", id, why)
			} else {
				passed++
			}
		}
	}
	unlisted := 0
	if *only == "" {
		for _, id := range slices.Sorted(maps.Keys(ran)) {
			if !listed[id] {
				fmt.Fprintf(stdout, "%s\tis in no suite\n", id)
				unlisted++
			}
		}
	}
	fmt.Fprintf(stdout, "gatecheck: %d of %d gate cases passed\n", passed, cases)
	if passed != cases || unlisted > 0 {
		return 1
	}
	return 0
}

type suite struct {
	name      string
	dirs, ids []string
}

var entry = regexp.MustCompile(`^(T-[A-Z]+-)([0-9]{3})(?:\.\.([0-9]{3}))?$`)

// parse reads the suites of a gates file, which hold each case once.
func parse(text string) ([]suite, error) {
	var suites []suite
	listed := map[string]bool{}
	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		head, list, _ := strings.Cut(line, ":")
		names := strings.Fields(head)
		if len(names) < 2 {
			return nil, fmt.Errorf("%q names no suite and its packages", head)
		}
		s := suite{name: names[0], dirs: names[1:]}
		for _, dir := range s.dirs {
			if dir != "." && (!strings.HasPrefix(dir, "./") || dir != "./"+path.Clean(dir)) {
				return nil, fmt.Errorf("%q is no package directory", dir)
			}
		}
		for _, e := range strings.Split(list, ",") {
			e = strings.TrimSpace(e)
			m := entry.FindStringSubmatch(e)
			if m == nil {
				return nil, fmt.Errorf("%q is no case and no range of them", e)
			}
			from, _ := strconv.Atoi(m[2])
			to, err := strconv.Atoi(m[3])
			if err != nil {
				to = from
			}
			if to < from {
				return nil, fmt.Errorf("the range %q is reversed", e)
			}
			for n := from; n <= to; n++ {
				id := fmt.Sprintf("%s%03d", m[1], n)
				if listed[id] {
					return nil, fmt.Errorf("%s is listed twice", id)
				}
				listed[id] = true
				s.ids = append(s.ids, id)
			}
		}
		suites = append(suites, s)
	}
	return suites, nil
}

// outcome is what the runs of a case in one package came to, under one name: Go calls a second subtest of a name NAME#01.
type outcome struct {
	pkg     string
	runs    int
	passed  bool
	skipped bool // it, or a subtest of it
}

// judge says why a case with these outcomes did not pass, or "".
func (s suite) judge(ran []*outcome) string {
	switch {
	case len(ran) == 0:
		return "did not run"
	case len(ran) > 1 || ran[0].runs > 1:
		return "ran more than once"
	case !slices.ContainsFunc(s.dirs, func(dir string) bool { return path.Join(module, dir) == ran[0].pkg }):
		return "ran in " + ran[0].pkg + ", which its suite does not name"
	case ran[0].skipped:
		return "skipped"
	case !ran[0].passed:
		return "failed"
	}
	return ""
}

type event struct{ Action, Package, Test, Output string }

var caseName = regexp.MustCompile(`^(T-[A-Z]+-[0-9]{3})(#[0-9]+)?$`)

// read gives each case's outcomes in a go test -json run, and prints the run's results.
func read(run io.Reader, stdout io.Writer) (map[string][]*outcome, error) {
	ran := map[string][]*outcome{}
	at := map[string]*outcome{}
	type test struct{ pkg, name string }
	said := map[test][]string{}
	show := func(t test) {
		fmt.Fprint(stdout, strings.Join(said[t], ""))
		delete(said, t)
	}
	for dec := json.NewDecoder(run); ; {
		var ev event
		if err := dec.Decode(&ev); err == io.EOF {
			return ran, nil
		} else if err != nil {
			return nil, err
		}
		t := test{ev.Package, ev.Test}
		switch {
		case ev.Action == "build-output":
			fmt.Fprint(stdout, ev.Output)
		case ev.Action == "output" && (ev.Test != "" || ev.Output != "PASS\n"):
			said[t] = append(said[t], ev.Output)
		case ev.Action == "fail" && ev.Test == "":
			// What is left of the package's tests are those a panic or the timeout cut off.
			for cut := range said {
				if cut.pkg == ev.Package && cut != t {
					show(cut)
				}
			}
			show(t)
		case ev.Action == "fail" || ev.Action == "pass" && ev.Test == "" || ev.Action == "skip" && ev.Test == "":
			show(t)
		case ev.Action == "pass" || ev.Action == "skip":
			delete(said, t)
		}
		names := strings.Split(ev.Test, "/")
		for i, name := range names {
			m := caseName.FindStringSubmatch(name)
			if m == nil {
				continue
			}
			key := ev.Package + " " + strings.Join(names[:i+1], "/")
			if at[key] == nil {
				at[key] = &outcome{pkg: ev.Package}
				ran[m[1]] = append(ran[m[1]], at[key])
			}
			o, own := at[key], i == len(names)-1
			switch {
			case ev.Action == "run" && own:
				o.runs++
			case ev.Action == "pass" && own:
				o.passed = true
			case ev.Action == "skip":
				o.skipped = true
			}
		}
	}
}
