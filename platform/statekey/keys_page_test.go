// SPDX-License-Identifier: BSD-3-Clause

package statekey_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/statekey"
)

const keysPage = "../../docs/reference/keys.md"

// constants are the package's own: the names of the classes, in order, and each word by its name.
func constants(t *testing.T) (classes []string, words map[string]string) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	words = map[string]string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			group, ok := d.(*ast.GenDecl)
			if !ok || group.Tok != token.CONST {
				continue
			}
			ofClasses := false
			for _, s := range group.Specs {
				c := s.(*ast.ValueSpec)
				if typed, ok := c.Type.(*ast.Ident); ok {
					ofClasses = typed.Name == "KeyClass"
				}
				for i, name := range c.Names {
					if ofClasses {
						classes = append(classes, name.Name)
					} else if i < len(c.Values) {
						if text, ok := c.Values[i].(*ast.BasicLit); ok && text.Kind == token.STRING {
							words[name.Name], _ = strconv.Unquote(text.Value)
						}
					}
				}
			}
		}
	}
	return classes, words
}

var (
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	pageHole  = regexp.MustCompile(`<[a-z]+>`)
	pageWords = regexp.MustCompile(`[a-z][a-z-]*`)
)

// keysDrift is how a page differs from the package: a class, or a word of a key, that no row has as its form, a value that no
// row tells, and a row that shows no key. A row of a table of keys opens with the form of one, but one of the table of classes
// may leave its word open, and ends with an example.
func keysDrift(page string, classes []string, words map[string]string) (out []string) {
	values := slices.Concat(statekey.UnitStates, statekey.PowerStates, statekey.Enablements, statekey.Healths,
		[]string{statekey.BootNone, statekey.Installing})
	shown := map[statekey.KeyClass]bool{}
	var forms, told []string
	table := ""
	for line := range strings.Lines(page) {
		line = strings.TrimSpace(line)
		if m, ok := strings.CutPrefix(line, "<!-- table: "); ok {
			table = strings.TrimSuffix(m, " -->")
		}
		if strings.HasPrefix(line, "#") {
			table = ""
		}
		spans := codeSpan.FindAllStringSubmatch(line, -1)
		if table == "" || !strings.HasPrefix(line, "| `") || len(spans) == 0 {
			continue
		}
		form := spans[0][1]
		text := form
		if table == "classes" {
			text = spans[len(spans)-1][1]
		}
		k, err := statekey.Parse(pageHole.ReplaceAllString(text, "x"))
		if err != nil {
			out = append(out, "no key: "+text)
			continue
		}
		forms = append(forms, pageWords.FindAllString(pageHole.ReplaceAllString(form, ""), -1)...)
		if table == "classes" {
			shown[k.Class()] = true
			continue
		}
		var said []string
		for _, s := range spans[1:] {
			said = append(said, s[1])
		}
		told = append(told, said...)
		for _, state := range statekey.States(k) {
			if !slices.Contains(said, state) {
				out = append(out, "the row of "+form+" lacks the value "+state)
			}
		}
	}
	for i, name := range classes {
		if !shown[statekey.KeyClass(i+1)] {
			out = append(out, "the class "+name+" has no row")
		}
	}
	for name, word := range words {
		if slices.Contains(values, word) && !slices.Contains(told, word) {
			out = append(out, "the value "+name+", "+word+", is told nowhere")
		}
		if !slices.Contains(values, word) && !slices.Contains(forms, word) {
			out = append(out, "the word "+name+", "+word+", has no row")
		}
	}
	slices.Sort(out)
	return out
}

func TestKeysPage(t *testing.T) {
	text, err := os.ReadFile(keysPage)
	if err != nil {
		t.Fatal(err)
	}
	page := string(text)
	classes, words := constants(t)
	if len(classes) < 10 || len(words) < 60 {
		t.Fatalf("the package reads as %d classes and %d words: its form has changed", len(classes), len(words))
	}
	for _, d := range keysDrift(page, classes, words) {
		t.Error(d)
	}
	for _, c := range []struct{ name, line, with, want string }{
		{"a class", "| `<computer>.cable.<port>`", "", "the class CableKey has no row"},
		{"a region", "| `<part>.link-width`", "", "the word LinkWidth, link-width, has no row"},
		{"an inner region", "| `<part>.supplies`", "", "the word Supplies, supplies, has no row"},
		{"a fault", "| `f:<part>.misseat`", "", "the word FaultMisseat, misseat, has no row"},
		{"a slot", "| `<part>.<firmware>.applying`", "", "the word Applying, applying, has no row"},
		{"a number of a part", "| `q:<part>.uuid`", "", "the word uuidWord, uuid, has no row"},
		{"the states of a power", "| `<part>.health`", "| `<part>.health` | `ok`, `warning` |",
			"the row of <part>.health lacks the value critical"},
		{"a form that is none", "| `<part>.health`", "| `<part>.wellness` |", "no key: <part>.wellness"},
	} {
		t.Run("a page that is wrong of "+c.name+" is told", func(t *testing.T) {
			at := strings.Index(page, "\n"+c.line) + 1
			if at == 0 {
				t.Fatalf("the page has no line %s", c.line)
			}
			end := at + strings.IndexByte(page[at:], '\n')
			if got := keysDrift(page[:at]+c.with+page[end:], classes, words); !slices.Contains(got, c.want) {
				t.Errorf("told %q, want %q", got, c.want)
			}
		})
	}
}
