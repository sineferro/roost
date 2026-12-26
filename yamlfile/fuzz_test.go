// SPDX-License-Identifier: BSD-3-Clause

package yamlfile_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/yamlfile"
)

// kinds are every error the reader returns.
var kinds = []error{yamlfile.ErrMissing, yamlfile.ErrRead, yamlfile.ErrNotRegular, yamlfile.ErrBytes, yamlfile.ErrFiles,
	yamlfile.ErrTotal, yamlfile.ErrSyntax, yamlfile.ErrEmpty, yamlfile.ErrDocuments, yamlfile.ErrNodes, yamlfile.ErrWidth,
	yamlfile.ErrDepth, yamlfile.ErrKeyWork, yamlfile.ErrAnchor, yamlfile.ErrAlias, yamlfile.ErrMerge, yamlfile.ErrTag,
	yamlfile.ErrUnknownField, yamlfile.ErrType, yamlfile.ErrVersion, yamlfile.ErrKind,
	yamlfile.ErrDuplicate}

// kind is the one of the reader's errors that err is.
func kind(err error) error {
	for _, k := range kinds {
		if errors.Is(err, k) {
			return k
		}
	}
	return err
}

// FuzzYAML holds the reader to its word: what it refuses, it refuses with one of its own errors, and what it takes
// keeps within every bound and carries no anchor, alias, merge key or custom tag.
func FuzzYAML(f *testing.F) {
	for _, seed := range []string{
		"a: 1", "[a, b]", "{a: 1, b: 2}", "[[a]]", wide(257), "a: 1\n---\nb: 2\n", "# c\n", "a: [", "a: &p x\nb: *p",
		"<<: {a: 1}", "'<<': 1", "a: !!str x", "a: !p x", "a: !!binary eA==",
		"apiVersion: roost/v1\nkind: Thing\nname: x", "apiVersion: roost/v1\nkind: Thing\nother: x",
		"apiVersion: roost/v1\nkind: Thing\nname: [x]",
		"apiVersion: v2\nkind: Thing", "{apiVersion: roost/v1, kind: Thing, name: }", "~", "!",
		"--- !!null\napiVersion: roost/v1\n",
		"apiVersion: roost/v1alpha1\nkind: Thing", "apiVersion: roost/v1\nkind: Other", "a: 1\nb: 2\na: 3", "a: 1\n'a': 2",
		"x: [{k: 1, k: 2}]", strings.Repeat("a: 0\n", 300), wide(300),
	} {
		f.Add([]byte(seed))
	}
	limits := yamlfile.Limits{Bytes: 8 << 10, Files: 1, Total: 8 << 10, Nodes: 2048, Width: 300, Depth: 8, KeyWork: 300 * 300}
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := yamlfile.New(limits).Parse(data)
		if err != nil {
			if !slices.ContainsFunc(kinds, func(k error) bool { return errors.Is(err, k) }) {
				t.Fatalf("Parse: %v is none of the reader's errors", err)
			}
			return
		}
		var nodes, keyWork int
		wideKey := false
		var walk func(n *yaml.Node, depth int)
		walk = func(n *yaml.Node, depth int) {
			nodes++
			w := len(n.Content)
			if n.Kind == yaml.MappingNode {
				w /= 2
				if w > 256 {
					keyWork += w * w
				}
				keys := map[[2]string]bool{}
				for i := 0; i < len(n.Content); i += 2 {
					k := n.Content[i]
					wideKey = wideKey || k.Kind != yaml.ScalarNode
					if k.ShortTag() == "!!merge" {
						t.Fatal("Parse took a merge key")
					}
					if id := [2]string{fmt.Sprint(k.Kind), k.Value}; keys[id] {
						t.Fatal("Parse took a key twice")
					} else {
						keys[id] = true
					}
				}
			}
			if depth > limits.Depth || w > limits.Width || n.Anchor != "" || n.Kind == yaml.AliasNode {
				t.Fatalf("Parse took a node at depth %d, width %d, anchor %t, kind %v", depth, w, n.Anchor != "", n.Kind)
			}
			if !slices.Contains([]string{"!!null", "!!bool", "!!int", "!!float", "!!str", "!!timestamp", "!!seq", "!!map", ""},
				n.ShortTag()) {
				t.Fatalf("Parse took the tag %q", n.ShortTag())
			}
			for _, c := range n.Content {
				walk(c, depth+1)
			}
		}
		walk(doc, 0)
		if nodes > limits.Nodes || keyWork > limits.KeyWork {
			t.Fatalf("Parse took %d nodes and %d key work", nodes, keyWork)
		}
		if err := yamlfile.New(limits).Walk(doc); err != nil {
			t.Fatalf("Walk refused what Parse took: %v", err)
		}
		if wideKey && bytes.Contains(data, []byte("#")) {
			return // the writer puts a comment after such a key in the place of its value
		}
		for _, mk := range []func() any{func() any { return new(thing) }, func() any { return new(map[string]any) },
			func() any { return new([]string) }} {
			v, w := mk(), mk()
			err := yamlfile.Decode(doc, v)
			if err != nil && !errors.Is(err, yamlfile.ErrUnknownField) && !errors.Is(err, yamlfile.ErrType) {
				t.Fatalf("Decode: %v is none of its errors", err)
			}
			text := yamlfile.DecodeText(data, w)
			if fmt.Sprint(text) != fmt.Sprint(err) || err == nil && fmt.Sprint(v) != fmt.Sprint(w) {
				t.Fatalf("DecodeText = %v and %v, Decode = %v and %v", text, w, err, v)
			}
		}
		// A document read in one parse is what its parts, taken one by one, make of it.
		var one, parts thing
		want := yamlfile.Header(doc, "Thing")
		if want == nil {
			want = yamlfile.DecodeText(data, &parts)
		}
		if doc.Content[0].ShortTag() == "!!null" { // whatever is tagged so, it is no document of a kind
			want = yamlfile.ErrVersion
		}
		if got := yamlfile.New(limits).Document(data, "Thing", &one, nil); !errors.Is(got, kind(want)) || want == nil &&
			one != parts {
			t.Fatalf("Document = %v and %+v, its parts %v and %+v", got, one, want, parts)
		}
		if err := yamlfile.Header(doc, "Thing"); err != nil && !errors.Is(err, yamlfile.ErrVersion) &&
			!errors.Is(err, yamlfile.ErrKind) && !errors.Is(err, yamlfile.ErrType) {
			t.Fatalf("Header: %v is none of its errors", err)
		}
	})
}

// FuzzMost holds the count Parse refuses a text by before parsing it to never fall short of the nodes the parser
// builds of it, every document's counted, whatever the text: a count short of them would let a tree past the bound be
// built after all.
func FuzzMost(f *testing.F) {
	for _, seed := range []string{
		"a", "a: 1", "[a, b]", "{a, b}", "{a: 1, b}", "- a\n- - b", "? a\n: b", "{? a}", "[a: b, c]", "[*a:b]", "[&a :b]",
		"[!t:x]", `{"a":1}`, "['a':b]", "[[a]:b]", "[a?b]", "a:b", "x: http://h:1/p", "- -1", "---\na\n---\nb", "a\n...\nb",
		"\xef\xbb\xbf---\na", "a: |\n  b: c\n  - d", "a: &x [1]\nb: *x", "{a: [1, {b: c}], d: }", "- !\n- b", "!", "{0}",
		"%YAML 1.2\n---\na", "a\r...\rb", "[ :b]", "{ :b}", "[a, :b]", "[a:]", "{a:}", "[a:,b]", "{a:,b}",
	} {
		f.Add([]byte(seed))
	}
	for _, br := range []string{"\u0085", "\u2028", "\u2029"} {
		for _, seed := range []string{"-%s-%s- a", "a:%sb:%sc: d", "a%s---%sb", "x:%s- a%s- b"} {
			f.Add([]byte(strings.ReplaceAll(seed, "%s", br)))
		}
	}
	list := []byte("- a\n- b\n- \u0085c\n- {d: e}\n")
	little, big := []byte{0xff, 0xfe}, []byte{0xfe, 0xff}
	for _, u := range utf16.Encode([]rune(string(list))) {
		little, big = append(little, byte(u), byte(u>>8)), append(big, byte(u>>8), byte(u))
	}
	f.Add(little)
	f.Add(big)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		built := 0
		var count func(n *yaml.Node)
		count = func(n *yaml.Node) {
			built++
			for _, c := range n.Content {
				count(c)
			}
		}
		dec := yaml.NewDecoder(bytes.NewReader(data))
		for {
			var doc yaml.Node
			if dec.Decode(&doc) != nil {
				break
			}
			count(&doc)
		}
		if most := yamlfile.Most(data); most < built {
			t.Fatalf("counted %d nodes of %q, and the parser built %d", most, data, built)
		}
	})
}
