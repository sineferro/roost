// SPDX-License-Identifier: BSD-3-Clause

package seriesfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/testing/tagdump"
)

const (
	head = "apiVersion: roost/v1\nkind: Series\ncaptures:\n"
	rest = "  - {dir: 000-rest}\n  - {dir: 001-rest}\n"
	hot  = `  - {dir: "002", trouble: hot, fault: part-hot, of: fan1, round: 1, step: 1, act: set, signal: fan1.temp, value: "95"}
  - {dir: "003", trouble: hot, fault: part-hot, of: fan1, round: 1, step: 2, act: machine-release, signal: fan1.temp, value: "40"}
`
	again = `  - {dir: "004", trouble: hot, fault: part-hot, of: fan1, round: 2, step: 1, signal: fan1.temp, value: "97"}
  - {dir: "005", trouble: hot, fault: part-hot, of: fan1, round: 2, step: 2, signal: fan1.temp, value: "40"}
`
	pulled = `  - {dir: "006", trouble: out, round: 1, step: 1}
  - {dir: "007", trouble: out, round: 1, step: 2}
`
)

func TestRead(t *testing.T) {
	s, err := Read([]byte(head + rest + hot + again + "  - {dir: 005-rest}\n" + pulled))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Captures) != 9 || !s.Captures[1].Rest() || s.Captures[2].Rest() {
		t.Fatalf("read %+v", s.Captures)
	}
	if want := (Capture{Dir: "003", Trouble: "hot", Fault: "part-hot", Of: "fan1", Round: 1, Step: 2, Act: "machine-release",
		Signal: "fan1.temp", Value: "40"}); s.Captures[3] != want {
		t.Errorf("the fourth capture is %+v, want %+v", s.Captures[3], want)
	}
}

var refusals = map[string]struct{ text, at string }{
	"one capture at rest":       {"  - {dir: a}\n" + hot, "/captures"},
	"none at rest at the start": {hot + rest, "/captures"},
	"a directory twice":         {rest + "  - {dir: 000-rest}\n", "/captures/2/dir"},
	"a directory elsewhere":     {rest + "  - {dir: ../a}\n", "/captures/2/dir"},
	"no directory":              {rest + "  - {trouble: out, round: 1, step: 1}\n", "/captures/2/dir"},
	"a round with no trouble":   {rest + "  - {dir: a, round: 1}\n", "/captures/2/trouble"},
	"a value with no signal":    {rest + "  - {dir: a, trouble: out, round: 1, step: 1, value: \"4\"}\n", "/captures/2/signal"},
	"a value that is no number": {rest + "  - {dir: a, trouble: out, round: 1, step: 1, signal: x, value: high}\n",
		"/captures/2/value"},
	"a trouble that is no word": {rest + "  - {dir: a, trouble: Too hot, round: 1, step: 1}\n", "/captures/2/trouble"},
	"a round left out":          {rest + strings.ReplaceAll(hot, "round: 1", "round: 2"), "/captures/2/round"},
	"a step left out":           {rest + strings.Replace(hot, "step: 2", "step: 3", 1), "/captures/3/step"},
	"a short round before another": {rest + hot + strings.Split(again, "\n")[0] + "\n  - {dir: a, trouble: hot, " +
		"fault: part-hot, of: fan1, round: 3, step: 1, signal: fan1.temp}\n", "/captures/5/round"},
	"a round longer than the first": {rest + hot + again + "  - {dir: a, trouble: hot, " +
		"fault: part-hot, of: fan1, round: 2, step: 3, signal: fan1.temp}\n", "/captures/6/step"},
	"a round of another part":    {rest + hot + strings.ReplaceAll(again, "of: fan1", "of: fan2"), "/captures/4/of"},
	"a round of another fault":   {rest + hot + strings.ReplaceAll(again, "part-hot", "part-out"), "/captures/4/fault"},
	"a round of another signal":  {rest + hot + strings.ReplaceAll(again, "fan1.temp", "fan2.temp"), "/captures/4/signal"},
	"a rest in the middle":       {rest + strings.Replace(hot, "\n", "\n  - {dir: r}\n", 1), "/captures/4/round"},
	"a text with a control byte": {rest + "  - {dir: a, trouble: out, round: 1, step: 1, of: \"a\\tb\"}\n", "/captures/2/of"},
}

func TestRefused(t *testing.T) {
	for name, c := range refusals {
		if _, err := Read([]byte(head + c.text)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), ": "+c.at+": ") {
			t.Errorf("%s: %v, want a refusal at %s", name, err, c.at)
		}
	}
	if _, err := Read([]byte(strings.Replace(head, "Series", "Tool", 1) + rest)); err == nil {
		t.Error("a file of another kind was read")
	}
}

// What is written reads as what it was, and says nothing of what a capture does not have.
func TestWrite(t *testing.T) {
	dir := t.TempDir()
	want, err := Read([]byte(head + rest + hot + again + pulled))
	if err != nil {
		t.Fatal(err)
	}
	if err := New().Write(dir); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.Captures = append(s.Captures, want.Captures...)
	if err := s.Write(dir); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, Name))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Read(text); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read back %+v, %v, want %+v", got, err, want)
	}
	begin := head + "  - dir: 000-rest\n  - dir: 001-rest\n  - dir: \"002\"\n    trouble: hot\n"
	if !strings.HasPrefix(string(text), begin) {
		t.Errorf("wrote\n%s\nwant it to begin with\n%s", text, begin)
	}
}

func TestBounds(t *testing.T) {
	text := func(n int) string {
		var b strings.Builder
		b.WriteString(head)
		for i := range n {
			fmt.Fprintf(&b, "  - {dir: c%d}\n", i)
		}
		return b.String()
	}
	if s, err := Read([]byte(text(MaxCaptures))); err != nil || len(s.Captures) != MaxCaptures {
		t.Errorf("a series of the most captures: %v", err)
	}
	if _, err := Read([]byte(text(MaxCaptures + 1))); err == nil {
		t.Error("a series of one more was read")
	}
	if _, err := Read([]byte(head + rest + "#" + strings.Repeat("x", MaxBytes))); err == nil {
		t.Error("a file past the bytes was read")
	}
}

func FuzzRead(f *testing.F) {
	f.Add(head + rest + hot + again + pulled)
	for _, c := range refusals {
		f.Add(head + c.text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		s, err := Read([]byte(text))
		if err != nil {
			return
		}
		if len(s.Captures) < 2 || !s.Captures[0].Rest() || !s.Captures[1].Rest() {
			t.Fatal("a series that does not begin at rest was read")
		}
	})
}

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(tagdump.Layout{
		Roots: []tagdump.Root{{File: Name, Kind: "Series", Reader: "yaml", Type: reflect.TypeFor[Series]()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, update.Asked()); err != nil {
		t.Error(err)
	}
}
