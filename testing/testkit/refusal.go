// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

var (
	refusalLine  = regexp.MustCompile(`: line [0-9]+(: |$)`)
	refusalPlace = regexp.MustCompile(`: /.*?(: |$)`)
)

// Unlined is the refusal of a file without the line it names, for a table of rows that differ in nothing but it.
func Unlined(why string) string { return refusalLine.ReplaceAllString(why, "$1") }

// Unplaced is the refusal of a file without the line and the place it names, for what holds of a cause wherever it is.
func Unplaced(why string) string {
	why = Unlined(why)
	if at := refusalPlace.FindStringSubmatchIndex(why); at != nil {
		why = why[:at[0]] + why[at[2]:]
	}
	return why
}

// Causes is each cause that the checks of the source files give a refusal: the text that ends a call of bad, invalid or
// refuse.
func Causes(t *testing.T, files ...string) []string {
	t.Helper()
	var out []string
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		found := len(out)
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			fn, named := call.Fun.(*ast.Ident)
			lit, text := call.Args[len(call.Args)-1].(*ast.BasicLit)
			if named && text && slices.Contains([]string{"bad", "invalid", "refuse"}, fn.Name) {
				cause, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, cause)
			}
			return true
		})
		if len(out) == found {
			t.Fatalf("%s gives no cause that this knows the form of", name)
		}
	}
	return out
}
