// SPDX-License-Identifier: BSD-3-Clause

package authortest

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/testing/machines"
)

// Printed is one proposal as printed: its comments, read back, and its YAML.
type Printed struct {
	Class, File, At, Mode string // Mode is "at", "replaces" or "create"
	Count                 int
	Judgements, Needs     []string
	Then, YAML            string
}

// ReadPrinted reads back what Propose printed, failing the test on a document that does not say what it is for.
func ReadPrinted(tb testing.TB, text string) []Printed {
	tb.Helper()
	var out []Printed
	for _, doc := range strings.Split(text, "---\n")[1:] {
		var f Printed
		var body []string
		for _, line := range strings.SplitAfter(doc, "\n") {
			c, ok := strings.CutPrefix(line, "# ")
			if !ok {
				body = append(body, line)
				continue
			}
			k, v, _ := strings.Cut(strings.TrimSuffix(c, "\n"), ": ")
			switch k {
			case "proposed":
				words := strings.Fields(v)
				f.Class = words[1]
				f.Count, _ = strconv.Atoi(words[2])
			case "file":
				f.File = v
			case "at", "replaces":
				f.Mode, f.At = k, v
			case "create":
				f.Mode = k
			case "judgement":
				f.Judgements = append(f.Judgements, v)
			case "needs capability":
				f.Needs = append(f.Needs, v)
			case "then":
				f.Then = v
			default:
				tb.Fatalf("a proposal holds a comment that is none of its own: %q", c)
			}
		}
		if f.Class == "" || f.File == "" || f.Mode == "" {
			tb.Fatalf("a proposal that does not say its class, file and place:\n%s", doc)
		}
		f.YAML = strings.Join(body, "")
		if f.YAML == "" && len(f.Judgements)+len(f.Needs) == 0 && f.Then == "" {
			tb.Fatalf("a proposal with no value that says nothing of why:\n%s", doc)
		}
		out = append(out, f)
	}
	return out
}

// Of is the ReadPrinted of class.
func Of(fs []Printed, class string) []Printed {
	return slices.DeleteFunc(slices.Clone(fs), func(f Printed) bool { return f.Class != class })
}

// YAMLOf is the YAML of the ReadPrinted of class at the place given, one after another.
func YAMLOf(fs []Printed, class, at string) string {
	var b strings.Builder
	for _, f := range Of(fs, class) {
		if f.At == at {
			b.WriteString(f.YAML)
		}
	}
	return b.String()
}

// ReadFile is the file rel of the roost at dir.
func ReadFile(tb testing.TB, dir, rel string) []byte {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

// WriteFile writes the file rel of the roost at dir, and the directories it lies in.
func WriteFile(tb testing.TB, dir, rel, body string) {
	tb.Helper()
	at := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
		tb.Fatal(err)
	}
}

// Edit replaces old with new in the file of the roost at dir, which must hold old.
func Edit(tb testing.TB, dir, file, old, new string) {
	tb.Helper()
	data := string(ReadFile(tb, dir, file))
	if !strings.Contains(data, old) {
		tb.Fatalf("%s does not hold %q", file, old)
	}
	WriteFile(tb, dir, file, strings.Replace(data, old, new, 1))
}

// The heads of the levels machine's empty error form that its unauthorised answer takes: its own, one that sends a
// header twice, and one in another order.
const (
	OwnHead   = ""
	TwiceHead = `[Content-Length, "${length}"], [OData-Version, "4.0"], [OData-Version, "4.0"], [Date, "${date}"]`
	OtherHead = `[Date, "${date}"], [Content-Length, "${length}"]`
)

// Answering adds to the roost at dir the capture name of the levels machine Answering a request with no credentials in
// its empty error form with the head given, running the image of the version given.
func Answering(tb testing.TB, dir, name, version, head string) {
	AnsweringWith(tb, dir, name, version, head, "")
}

// AnsweringWith is Answering with the body given, none where it is empty.
func AnsweringWith(tb testing.TB, dir, name, version, head, body string) {
	tb.Helper()
	answer := "{status: 401, form: empty}"
	if body != "" {
		answer = "{status: 401, form: empty, body: '" + body + "'}"
	}
	changes := []machines.Change{machines.Replace("machines/levels.yaml", "answers:\n",
		"answers:\n  unauthorized: "+answer+"\n")}
	if version != "L1" {
		changes = append(changes, machines.Replace("machines/levels.yaml", "Version: IMG-ALPHA-STD-L1.bin",
			"Version: IMG-ALPHA-STD-"+version+".bin"))
	}
	if head != OwnHead {
		changes = append(changes, machines.Replace("machines/levels.yaml",
			`empty: {headers: [[Content-Length, "${length}"], [Date, "${date}"]]}`, `empty: {headers: [`+head+`]}`))
	}
	Probed(tb, dir, machines.Crafted(tb, changes...), "levels", name)
}

// AnsweringAll is a new roost holding a capture Answering for each of the names, each "name version head".
func AnsweringAll(tb testing.TB, captures ...[3]string) string {
	tb.Helper()
	dir := Empty(tb)
	for _, c := range captures {
		Answering(tb, dir, c[0], c[1], c[2])
	}
	return dir
}

// Judged is the count of the one fragment at set that judges why, and the rows fs proposes in set.
func Judged(tb testing.TB, fs []Printed, set, why string) (count, rows int) {
	tb.Helper()
	n := 0
	for _, f := range Of(fs, "quantity") {
		switch {
		case f.File == set && slices.Equal(f.Judgements, []string{why}) && f.YAML == "":
			count, n = f.Count, n+1
		case f.File == set && f.At == "/stated" && f.YAML != "":
			rows++
		}
	}
	if n > 1 {
		tb.Errorf("%d fragments judge %q, want them counted in one", n, why)
	}
	return count, rows
}
