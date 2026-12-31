// SPDX-License-Identifier: BSD-3-Clause

package yamlfile_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// roomy bounds nothing a row does not set itself.
var roomy = yamlfile.Limits{Bytes: 1 << 20, Files: 16, Total: 1 << 20, Nodes: 1 << 16, Width: 1 << 12, Depth: 64,
	KeyWork: 1 << 30}

func with(edit func(*yamlfile.Limits)) yamlfile.Limits {
	l := roomy
	edit(&l)
	return l
}

// wide is a flow mapping of n distinct keys.
func wide(n int) string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = "k" + strconv.Itoa(i) + ": 1"
	}
	return "{" + strings.Join(keys, ", ") + "}\n"
}

// thing is a document the decoding rows decode into.
type thing struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Name       string `yaml:"name"`
}

// Each row reads its files in order through one reader; the last one decides the outcome. A refused row wants the
// error to be the reader's own value, which carries no byte of the input.
func TestRefusals(t *testing.T) {
	const planted = "PLANTEDzq"
	one, two := "a: "+planted, "b: "+planted
	type row struct {
		name   string
		limits yamlfile.Limits
		files  []string
		decode bool // decode the last file into a thing and check its header
		want   error
	}
	rows := []row{
		{"bytes at the bound", with(func(l *yamlfile.Limits) { l.Bytes = len(one) }), []string{one}, false, nil},
		{"bytes one past", with(func(l *yamlfile.Limits) { l.Bytes = len(one) - 1 }), []string{one}, false,
			yamlfile.ErrBytes},
		{"files at the bound", with(func(l *yamlfile.Limits) { l.Files = 2 }), []string{"a: 1", "b: 2"}, false, nil},
		{"files one past", with(func(l *yamlfile.Limits) { l.Files = 2 }), []string{"a: 1", "b: 2", one},
			false, yamlfile.ErrFiles},
		{"total at the bound", with(func(l *yamlfile.Limits) { l.Total = len(one) + len(two) }), []string{one, two},
			false, nil},
		{"total one past", with(func(l *yamlfile.Limits) { l.Total = len(one) + len(two) - 1 }), []string{one, two},
			false, yamlfile.ErrTotal},
		// a document, its sequence and two scalars per file, written so the count before parsing is exact
		{"nodes at the bound", with(func(l *yamlfile.Limits) { l.Nodes = 8 }), []string{"- a\n- b", "- c\n- " + planted},
			false, nil},
		{"nodes one past", with(func(l *yamlfile.Limits) { l.Nodes = 7 }), []string{"- a\n- b", "- c\n- " + planted},
			false, yamlfile.ErrNodes},
		{"sequence width at the bound", with(func(l *yamlfile.Limits) { l.Width = 3 }), []string{"[a, b, " + planted + "]"},
			false, nil},
		{"sequence width one past", with(func(l *yamlfile.Limits) { l.Width = 2 }), []string{"[a, b, " + planted + "]"},
			false, yamlfile.ErrWidth},
		{"mapping width, in pairs, at the bound", with(func(l *yamlfile.Limits) { l.Width = 2 }),
			[]string{"{a: 1, b: " + planted + "}"}, false, nil},
		{"mapping width, in pairs, one past", with(func(l *yamlfile.Limits) { l.Width = 1 }),
			[]string{"{a: 1, b: " + planted + "}"}, false, yamlfile.ErrWidth},
		// the document, two sequences, the scalar
		{"depth at the bound", with(func(l *yamlfile.Limits) { l.Depth = 3 }), []string{"[[" + planted + "]]"}, false, nil},
		{"depth one past", with(func(l *yamlfile.Limits) { l.Depth = 2 }), []string{"[[" + planted + "]]"}, false,
			yamlfile.ErrDepth},
		// a mapping wider than 256 costs its width squared, across files
		{"key work at the bound", with(func(l *yamlfile.Limits) { l.KeyWork = 2 * 257 * 257 }),
			[]string{wide(257), wide(257)}, false, nil},
		{"key work one past", with(func(l *yamlfile.Limits) { l.KeyWork = 2*257*257 - 1 }),
			[]string{wide(257), wide(257)}, false, yamlfile.ErrKeyWork},
		{"a mapping of 256 costs no key work", with(func(l *yamlfile.Limits) { l.KeyWork = 0 }),
			[]string{wide(256)}, false, nil},
		{"distinct keys", roomy, []string{"a: 1\nb: " + planted}, false, nil},
		{"a key twice", roomy, []string{"a: 1\nb: 2\na: " + planted}, false, yamlfile.ErrDuplicate},
		{"a key twice, once quoted", roomy, []string{"a: 1\n'a': " + planted}, false, yamlfile.ErrDuplicate},
		{"a key twice, deep down", roomy, []string{"x: [{" + planted + ": 1, " + planted + ": 2}]"}, false,
			yamlfile.ErrDuplicate},
		{"one document", roomy, []string{"a: " + planted + "\n"}, false, nil},
		{"two documents", roomy, []string{"a: 1\n---\nb: " + planted + "\n"}, false, yamlfile.ErrDocuments},
		{"no document", roomy, []string{"# " + planted + "\n"}, false, yamlfile.ErrEmpty},
		{"not YAML", roomy, []string{"a: [" + planted + "\n"}, false, yamlfile.ErrSyntax},
		{"no anchor", roomy, []string{"a: " + planted}, false, nil},
		{"an anchor", roomy, []string{"a: &" + planted + " x"}, false, yamlfile.ErrAnchor},
		{"an alias", roomy, []string{"a: &" + planted + " x\nb: *" + planted}, false, yamlfile.ErrAlias},
		{"a quoted << is a plain key", roomy, []string{"'<<': " + planted}, false, nil},
		{"a merge key", roomy, []string{"<<: {a: " + planted + "}"}, false, yamlfile.ErrMerge},
		{"a core tag", roomy, []string{"a: !!str " + planted}, false, nil},
		{"a custom tag", roomy, []string{"a: !" + planted + " x"}, false, yamlfile.ErrTag},
		{"a binary tag", roomy, []string{"a: !!binary " + planted}, false, yamlfile.ErrTag},
		{"known fields", roomy, []string{"apiVersion: roost/v1\nkind: Thing\nname: " + planted}, true, nil},
		{"an unknown field", roomy, []string{"apiVersion: roost/v1\nkind: Thing\n" + planted + ": x"}, true,
			yamlfile.ErrUnknownField},
		{"a field of the wrong type", roomy, []string{"apiVersion: roost/v1\nkind: Thing\nname: [" + planted + "]"}, true,
			yamlfile.ErrType},
		{"another kind", roomy, []string{"apiVersion: roost/v1\nkind: " + planted + "\nname: x"}, true, yamlfile.ErrKind},
		{"roost/v1alpha1 is an unknown version", roomy,
			[]string{"apiVersion: roost/v1alpha1\nkind: Thing\nname: " + planted}, true, yamlfile.ErrVersion},
		{"another version", roomy, []string{"apiVersion: " + planted + "\nkind: Thing\nname: x"}, true,
			yamlfile.ErrVersion},
	}
	for _, c := range rows {
		t.Run(c.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for i, f := range c.files {
				fsys[string(rune('a'+i))+".yaml"] = &fstest.MapFile{Data: []byte(f)}
			}
			r := yamlfile.New(c.limits)
			var err error
			for i := range c.files {
				var data []byte
				var doc *yaml.Node
				if data, err = r.File(fsys, string(rune('a'+i))+".yaml"); err != nil {
					break
				}
				if doc, err = r.Parse(data); err != nil {
					break
				}
				if c.decode && i == len(c.files)-1 {
					if err = yamlfile.Header(doc, "Thing"); err == nil {
						err = yamlfile.Decode(doc, new(thing))
						if text := yamlfile.DecodeText(data, new(thing)); fmt.Sprint(text) != fmt.Sprint(err) {
							t.Fatalf("DecodeText = %v, Decode = %v", text, err)
						}
					}
				}
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if err != nil && strings.Contains(testkit.Unplaced(err.Error()), planted) {
				t.Fatalf("err = %q quotes the input", err)
			}
		})
	}
}

// Parse bounds what it is handed, as well as what File reads.
func TestParseBytes(t *testing.T) {
	const text = "a: 12345"
	if _, err := yamlfile.New(with(func(l *yamlfile.Limits) { l.Bytes = len(text) })).Parse([]byte(text)); err != nil {
		t.Errorf("Parse at the bound = %v, want it taken", err)
	}
	if _, err := yamlfile.New(with(func(l *yamlfile.Limits) { l.Bytes = len(text) - 1 })).Parse([]byte(text)); err !=
		yamlfile.ErrBytes {
		t.Errorf("Parse one past the bound = %v, want ErrBytes", err)
	}
}

// parsed is text as a node tree, read with no bound that matters.
func parsed(t *testing.T, text string) *yaml.Node {
	t.Helper()
	doc, err := yamlfile.New(roomy).Parse([]byte(text))
	if err != nil {
		t.Fatalf("Parse(%q) = %v", text, err)
	}
	return doc
}

// joined is a mapping document holding the pairs of both.
func joined(a, b *yaml.Node) *yaml.Node {
	m := *a.Content[0]
	m.Content = append(slices.Clone(m.Content), b.Content[0].Content...)
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{&m}}
}

// Walk holds a tree built from parsed ones, such as a merge, to the same limits and budgets.
func TestWalk(t *testing.T) {
	a, b := parsed(t, "a: 1\nb: 2\n"), parsed(t, "c: 3\n")
	t.Run("a merged mapping at the width bound is taken; one wider is refused", func(t *testing.T) {
		if err := yamlfile.New(with(func(l *yamlfile.Limits) { l.Width = 3 })).Walk(joined(a, b)); err != nil {
			t.Errorf("Walk = %v at the bound", err)
		}
		if err := yamlfile.New(with(func(l *yamlfile.Limits) { l.Width = 2 })).Walk(joined(a, b)); !errors.Is(err,
			yamlfile.ErrWidth) {
			t.Errorf("Walk = %v, want ErrWidth", err)
		}
	})
	t.Run("a merged mapping holding a key twice is refused", func(t *testing.T) {
		if err := yamlfile.New(roomy).Walk(joined(a, a)); !errors.Is(err, yamlfile.ErrDuplicate) {
			t.Errorf("Walk = %v, want ErrDuplicate", err)
		}
	})
	t.Run("the walk shares the nodes budget with what was parsed", func(t *testing.T) {
		// the first parse counts 6 nodes and the merged tree 8
		for nodes, want := range map[int]error{14: nil, 13: yamlfile.ErrNodes} {
			r := yamlfile.New(with(func(l *yamlfile.Limits) { l.Nodes = nodes }))
			if _, err := r.Parse([]byte("a: 1\nb: 2\n")); err != nil {
				t.Fatal(err)
			}
			if err := r.Walk(joined(a, b)); err != want {
				t.Errorf("Nodes %d: Walk = %v, want %v", nodes, err, want)
			}
		}
	})
}

// allocated is the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// The decoder compares every pair of a mapping's keys and spends an error string on each equal pair, so a key
// repeated thousands of times costs gigabytes unless it is refused first.
func TestCost(t *testing.T) {
	const most = 16 << 20
	twice := strings.Repeat("a: 0\n", 4096)
	dups := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for range 4096 {
		dups.Content = append(dups.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0"})
	}
	built := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{dups}}
	wideDoc := parsed(t, wide(4096))
	for name, c := range map[string]struct {
		run  func() error
		want error
	}{
		"Parse of a key 4096 times": {func() error {
			_, err := yamlfile.New(roomy).Parse([]byte(twice))
			return err
		}, yamlfile.ErrDuplicate},
		"Decode of a key 4096 times": {func() error { return yamlfile.Decode(built, new(thing)) }, yamlfile.ErrDuplicate},
		"Header of a key 4096 times": {func() error { return yamlfile.Header(built, "Thing") }, yamlfile.ErrDuplicate},
		"Decode of 4096 distinct keys": {func() error { return yamlfile.Decode(wideDoc, new(thing)) },
			yamlfile.ErrUnknownField},
		"Decode of 4096 keys into a map": {func() error { return yamlfile.Decode(wideDoc, new(map[string]int)) }, nil},
		"Header of 4096 distinct keys":   {func() error { return yamlfile.Header(wideDoc, "Thing") }, yamlfile.ErrVersion},
	} {
		var err error
		if n := allocated(func() { err = c.run() }); !errors.Is(err, c.want) || n > most {
			t.Errorf("%s: err %v after %d bytes; want %v within %d", name, err, n, c.want, most)
		}
	}
}

// DecodeText reads the text the document was parsed from rather than writing the tree out again, which costs about a
// kilobyte a node: it costs a few hundred bytes a node, as the decoder's own tree does.
func TestDecodeTextCost(t *testing.T) {
	const items, most = 4000, 512
	var b strings.Builder
	b.WriteString("list:\n")
	for i := range items {
		fmt.Fprintf(&b, "  - {leaf: v%d}\n", i)
	}
	text := []byte(b.String())
	doc := parsed(t, string(text))
	// the document, its mapping, a key and the list, and a mapping, its key and its value an item
	bound := uint64(most * (4 + 3*items))
	var err error
	if n := allocated(func() { err = yamlfile.DecodeText(text, new(outer)) }); err != nil || n > bound {
		t.Errorf("DecodeText: err %v after %d bytes, want nil within %d", err, n, bound)
	}
	if n := allocated(func() { err = yamlfile.Decode(doc, new(outer)) }); err != nil || n <= bound {
		t.Errorf("Decode: err %v after %d bytes, want more than %d, or the case tells the two apart by nothing", err, n, bound)
	}
}

// counted is a kind with a number, and a part kept as it is written.
type counted struct {
	Header struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
	} `yaml:",inline"`
	Count int       `yaml:"count"`
	Body  yaml.Node `yaml:"body"`
}

func TestDocument(t *testing.T) {
	const head = "apiVersion: roost/v1\nkind: Thing\n"
	unwanted := errors.New("is not wanted")
	for _, c := range []struct {
		name, text string
		look       func(*yaml.Node) error
		want       error
	}{
		{"a document", head + "count: 3\n", nil, nil},
		{"another version", "apiVersion: v1\nkind: Thing\n", nil, yamlfile.ErrVersion},
		{"another kind", "apiVersion: roost/v1\nkind: Other\n", nil, yamlfile.ErrKind},
		{"a null", "~", nil, yamlfile.ErrVersion},
		{"a mapping tagged as a null", "--- !!null\n" + head, nil, yamlfile.ErrVersion},
		{"a null with an anchor", "&a ~", nil, yamlfile.ErrAnchor},
		{"no document", "# c\n", nil, yamlfile.ErrEmpty},
		{"no YAML", head + "count: [\n", nil, yamlfile.ErrSyntax},
		{"a number in octal", head + "count: 010\n", nil, yamlfile.ErrNumber},
		{"an unknown field", head + "other: 1\n", nil, yamlfile.ErrUnknownField},
		{"an unknown field in a list", "[a]", nil, yamlfile.ErrType},
		{"a value of another type", head + "count: [1]\n", nil, yamlfile.ErrType},
		{"an alias", head + "body: &a [1]\ncount: *a\n", nil, yamlfile.ErrAlias},
		{"a key twice", head + "count: 3\ncount: 3\n", nil, yamlfile.ErrDuplicate},
		{"too many nodes", head + "body: [" + strings.Repeat("a, ", 40) + "a]\n", nil, yamlfile.ErrNodes},
		{"what look refuses", head + "other: 1\n", func(*yaml.Node) error { return unwanted }, unwanted},
		{"a second document, whatever the first is", "kind: Other\n---\na: 1\n", nil, yamlfile.ErrDocuments},
	} {
		y := yamlfile.New(with(func(l *yamlfile.Limits) { l.Nodes = 40 }))
		var v counted
		if err := y.Document([]byte(c.text), "Thing", &v, c.look); !errors.Is(err, c.want) || c.want == nil && v.Count != 3 {
			t.Errorf("%s: %v and a count of %d, want %v", c.name, err, v.Count, c.want)
		}
	}
	t.Run("look is shown the whole tree, whose parts are those read", func(t *testing.T) {
		var v counted
		var body *yaml.Node
		y := yamlfile.New(roomy)
		if err := y.Document([]byte(head+"body: {a: 1}\n"), "Thing", &v, func(doc *yaml.Node) error {
			body = yamlfile.Below(doc, "body")
			return nil
		}); err != nil || body == nil || v.Body.Content[0] != body.Content[0] {
			t.Errorf("Document = %v, its body %+v, want that of the tree %+v", err, v.Body, body)
		}
		if n := roomy.Nodes - y.NodesLeft(); n != 10 {
			t.Errorf("%d nodes counted, want 10", n)
		}
	})
}

func TestCharge(t *testing.T) {
	y := yamlfile.New(yamlfile.Limits{Nodes: 10})
	for _, c := range []struct {
		nodes int
		want  error
	}{{4, nil}, {6, nil}, {1, yamlfile.ErrNodes}} {
		if err := y.Charge(c.nodes); err != c.want {
			t.Errorf("%d nodes more: %v, want %v", c.nodes, err, c.want)
		}
	}
}

// A value left empty reads as null, from the text and from a tree written out again alike: the writer would make an
// empty string of one in a flow mapping, and no document of an empty root.
func TestNullLeftEmpty(t *testing.T) {
	for _, text := range []string{"{Health: }", "{Health}", "{? Health}", "Health:", "Health: !!null", "{Health: ~}"} {
		var fromText, fromTree map[string]any
		if err := yamlfile.DecodeText([]byte(text), &fromText); err != nil {
			t.Fatalf("DecodeText(%q) = %v", text, err)
		}
		if err := yamlfile.Decode(parsed(t, text), &fromTree); err != nil {
			t.Fatalf("Decode(%q) = %v", text, err)
		}
		for _, got := range []map[string]any{fromText, fromTree} {
			if v, ok := got["Health"]; !ok || v != nil {
				t.Errorf("%q reads as %#v, want Health null", text, got)
			}
		}
	}
	root := parsed(t, "!")
	for name, err := range map[string]error{"DecodeText": yamlfile.DecodeText([]byte("!"), new(thing)),
		"Decode": yamlfile.Decode(root, new(thing))} {
		if err != nil {
			t.Errorf("%s of an empty root = %v, want it read as null", name, err)
		}
	}
}

// Parse counts what the text's structure could hold before it builds a node, so a text dense with nodes is refused at
// the cost of a pass over its bytes, not of the tree it would make.
func TestParseCountsFirst(t *testing.T) {
	const items = 1000
	list := []byte(strings.Repeat("- a\n", items)) // the document, the sequence and its items: as many as it counts
	for _, c := range []struct {
		nodes int
		want  error
	}{{items + 2, nil}, {items + 1, yamlfile.ErrNodes}} {
		if _, err := yamlfile.New(with(func(l *yamlfile.Limits) { l.Nodes = c.nodes })).Parse(list); err != c.want {
			t.Errorf("a list of %d within %d nodes: %v, want %v", items, c.nodes, err, c.want)
		}
	}
	dense := []byte("[" + strings.Repeat("0,", 512<<10) + "0]")
	var err error
	if n := allocated(func() {
		_, err = yamlfile.New(with(func(l *yamlfile.Limits) { l.Bytes, l.Nodes = 2<<20, 64<<10 })).Parse(dense)
	}); err != yamlfile.ErrNodes || n > 64<<10 {
		t.Errorf("a dense text of %d bytes: %v after %d bytes, want %v within %d", len(dense), err, n, yamlfile.ErrNodes, 64<<10)
	}
	// a shared reader counts a file against what its earlier files left of the budget
	r := yamlfile.New(with(func(l *yamlfile.Limits) { l.Nodes, l.Width = 64<<10, 64<<10 }))
	if _, err := r.Parse([]byte(strings.Repeat("- a\n", 60<<10))); err != nil {
		t.Fatal(err)
	}
	second := []byte("[" + strings.Repeat("0,", 4<<10) + "0]")
	if n := allocated(func() { _, err = r.Parse(second) }); err != yamlfile.ErrNodes || n > 64<<10 {
		t.Errorf("a second text of %d bytes past what the first left: %v after %d bytes, want %v within %d", len(second), err,
			n, yamlfile.ErrNodes, 64<<10)
	}
}

// fifo is a named pipe nobody writes, which blocks whoever opens it to read without O_NONBLOCK.
func fifo(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "pipe.yaml")
	if err := syscall.Mkfifo(name, 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestFile(t *testing.T) {
	fsys := fstest.MapFS{"dir/a.yaml": &fstest.MapFile{Data: []byte("a: 1\n")}}
	r := yamlfile.New(roomy)
	if data, err := r.File(fsys, "dir/a.yaml"); err != nil || string(data) != "a: 1\n" {
		t.Errorf("File(a regular file) = %q, %v; want its bytes", data, err)
	}
	if _, err := r.File(fsys, "absent.yaml"); err != yamlfile.ErrMissing {
		t.Errorf("File(absent) = %v, want ErrMissing", err)
	}
	if _, err := r.File(fsys, "dir"); err != yamlfile.ErrNotRegular {
		t.Errorf("File(a directory) = %v, want ErrNotRegular", err)
	}
	pipe := fifo(t)
	if _, err := r.File(os.DirFS(filepath.Dir(pipe)), filepath.Base(pipe)); err != yamlfile.ErrNotRegular {
		t.Errorf("File(a FIFO) = %v, want ErrNotRegular", err)
	}
	// Without a stat of its own, an fsys would open the FIFO to stat it, and block.
	if _, err := r.File(statless{os.DirFS(filepath.Dir(pipe))}, filepath.Base(pipe)); err != yamlfile.ErrRead {
		t.Errorf("File(an fsys that cannot stat) = %v, want ErrRead", err)
	}
}

// statless is a directory that cannot stat a file without opening it.
type statless struct{ fs fs.FS }

func (s statless) Open(name string) (fs.File, error) { return s.fs.Open(name) }

func TestMerge(t *testing.T) {
	node := func(t *testing.T, s string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(s), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Content[0]
	}
	t.Run("a patch merges mappings, replaces anything else and removes what it nulls", func(t *testing.T) {
		got, err := yamlfile.Merge(node(t, "{a: {b: 1, c: 2}, d: [1], e: 3}"),
			node(t, "{a: {b: 9}, d: [2], e: null, f: 4}"), 4, never)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := got.Decode(&v); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(v) != "map[a:map[b:9 c:2] d:[2] f:4]" {
			t.Errorf("Merge = %v", v)
		}
	})
	t.Run("a mapping merged to the width loads; one wider is refused, as is a key that is no scalar", func(t *testing.T) {
		if _, err := yamlfile.Merge(node(t, "{a: 1}"), node(t, "{b: 2}"), 2, never); err != nil {
			t.Errorf("Merge to the width = %v", err)
		}
		if _, err := yamlfile.Merge(node(t, "{a: 1}"), node(t, "{b: 2, c: 3}"), 2, never); err != yamlfile.ErrWidth {
			t.Errorf("Merge past the width = %v, want ErrWidth", err)
		}
		if _, err := yamlfile.Merge(node(t, "{a: 1}"), node(t, "{[b]: 2}"), 2, never); err != yamlfile.ErrType {
			t.Errorf("Merge of a sequence key = %v, want ErrType", err)
		}
	})
}

func TestMergeWhole(t *testing.T) {
	node := func(s string) *yaml.Node {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(s), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Content[0]
	}
	// a mapping naming w is taken whole
	whole := func(n *yaml.Node) bool {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "w" {
				return true
			}
		}
		return false
	}
	t.Run("a mapping the callback takes whole replaces its target, and any other merges", func(t *testing.T) {
		got, err := yamlfile.Merge(node("{a: {w: 1, b: 2}, c: {b: 2}}"), node("{a: {w: 3}, c: {d: 4}}"), 4, whole)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := got.Decode(&v); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(v) != "map[a:map[w:3] c:map[b:2 d:4]]" {
			t.Errorf("Merge = %v", v)
		}
	})
}

// never takes no mapping whole.
func never(*yaml.Node) bool { return false }

func TestReadFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "f.yaml")
	if err := os.WriteFile(name, []byte("a: 12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := yamlfile.ReadFile(name, 8); err != nil || string(data) != "a: 12345" {
		t.Errorf("ReadFile at the bound = %q, %v; want its bytes", data, err)
	}
	if _, err := yamlfile.ReadFile(name, 7); err != yamlfile.ErrBytes {
		t.Errorf("ReadFile one past the bound = %v, want ErrBytes", err)
	}
	if _, err := yamlfile.ReadFile(filepath.Join(filepath.Dir(name), "absent"), 8); err != yamlfile.ErrRead {
		t.Errorf("ReadFile(absent) = %v, want ErrRead", err)
	}
	if _, err := yamlfile.ReadFile(filepath.Dir(name), 8); err != yamlfile.ErrNotRegular {
		t.Errorf("ReadFile(a directory) = %v, want ErrNotRegular", err)
	}
	if _, err := yamlfile.ReadFile(fifo(t), 8); err != yamlfile.ErrNotRegular {
		t.Errorf("ReadFile(a FIFO) = %v, want ErrNotRegular", err)
	}
}

type outer struct {
	Inner *struct {
		Leaf string `yaml:"leaf"`
	} `yaml:"inner"`
	List []struct {
		Leaf string `yaml:"leaf"`
	} `yaml:"list"`
	Table map[string]struct {
		Leaf string `yaml:"leaf"`
	} `yaml:"table"`
}

// A refusal says on which line and at which key of the file it is, and what is read there.
func TestPlaces(t *testing.T) {
	type doc struct {
		API    string            `yaml:"apiVersion"`
		Kind   string            `yaml:"kind"`
		Name   string            `yaml:"name"`
		Port   uint8             `yaml:"port"`
		Wait   time.Duration     `yaml:"wait"`
		Ready  bool              `yaml:"ready"`
		Inner  *struct{ A int }  `yaml:"inner"`
		List   []struct{ A int } `yaml:"list"`
		Table  map[string]string `yaml:"table"`
		Any    any               `yaml:"any"`
		Marker map[string]struct{}
	}
	head := "apiVersion: roost/v1\nkind: Thing\n"
	const mistyped = "has a value of the wrong type: line "
	for text, want := range map[string]string{
		"apiVersion: tyto/v2\nkind: Thing\n": "has an unknown version: line 1: /apiVersion: not roost/v1, which is read here; " +
			"a later release may read it",
		"kind: Thing\n":                        "has an unknown version: /apiVersion: left out, where roost/v1 is read",
		"apiVersion: roost/v1\nkind: Things\n": "is of another kind: line 2: /kind: not Thing, which is read here",
		head + "nmae: x\n": "has an unknown field: line 3: /nmae: the keys here are any, apiVersion, inner, kind, " +
			"list, marker, name, port, ready, table, wait; a later release may read more",
		head + "list: [{? 'a: b\n\n  c' : 1}]\n": "has an unknown field: line 3: /list/0/a%3A b%0Ac: the keys here are a; " +
			"a later release may read more",
		head + "list:\n  - {a: 1}\n  - {b: 1}\n": "has an unknown field: line 5: /list/1/b: the keys here are a; " +
			"a later release may read more",
		head + "name: [x]\n":                  mistyped + "3: /name: a list, where a text is read",
		head + "\nready: yes please\n":        mistyped + "4: /ready: a text, where true or false is read",
		head + "inner: {a: {}}\n":             mistyped + "3: /inner/a: a mapping, where a whole number is read",
		head + "port: 300\n":                  mistyped + "3: /port: a number past what this key takes",
		head + "port: 99999999999999999999\n": mistyped + "3: /port: a number past what this key takes",
		head + "port: 010\n":                  yamlfile.ErrNumber.Error() + ": line 3: /port",
		head + "wait: 5\n": mistyped +
			"3: /wait: a number, where a length of time as 31s, 5m or 1h is read",
		head + "name: a\nname: b\n": "has a key twice: line 4: /name",
		head + "name: a\n   x: b\n": yamlfile.ErrSyntax.Error() +
			": line 4: mapping values are not allowed in this context",
		head + "list: [~, {a: 1}]\n":                           "a null, which would read as left out: line 3: /list/0",
		head + "table:\n  a/b: ~\n":                            "a null, which would read as left out: line 4: /table/a~1b",
		head + "any: [~]\nmarker: {a: ~}\nname: ~\ninner: ~\n": "",
	} {
		got := ""
		if err := yamlfile.New(roomy).Document([]byte(text), "Thing", new(doc), nil); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", text, got, want)
		}
	}
}

// An unknown field is refused wherever it lies: behind a pointer, in a list or in a map's values.
func TestKnownFields(t *testing.T) {
	for text, want := range map[string]error{
		"inner: {leaf: x}\nlist: [{leaf: y}]\ntable: {k: {leaf: z}}": nil,
		"inner: {other: x}":             yamlfile.ErrUnknownField,
		"list: [{leaf: y}, {other: y}]": yamlfile.ErrUnknownField,
		"table: {k: {other: z}}":        yamlfile.ErrUnknownField,
		"inner: {leaf: [x]}":            yamlfile.ErrType,
	} {
		if err := yamlfile.Decode(parsed(t, text), new(outer)); !errors.Is(err, want) {
			t.Errorf("Decode(%q) = %v, want %v", text, err, want)
		}
		if err := yamlfile.DecodeText([]byte(text), new(outer)); !errors.Is(err, want) {
			t.Errorf("DecodeText(%q) = %v, want %v", text, err, want)
		}
	}
}

// A number written as a fraction is refused where a whole one is read, as the decoder would cut it, and so is one past what 64
// bits hold, which the decoder would read as another.
func TestCutNumbers(t *testing.T) {
	type doc struct {
		Int   int
		Byte  *uint8
		Big   uint64
		List  []int64
		Table map[string]struct{ A int }
		Part  float64
		Text  string
	}
	for text, want := range map[string]string{
		"int: 4.9": "line 1: /int", "int: -4.9": "line 1: /int", "int: 1e-1": "line 1: /int", "byte: 4.9": "line 1: /byte",
		"text: a\nlist: [4, 4.9]": "line 2: /list/1", "table: {k: {a: 0.5}}": "line 1: /table/k/a",
		"int: 4.0": "line 1: /int", "int: 1e1": "line 1: /int", "int: -4": "", "part: 4.9": "", "text: 4.9": "",
		"big: 18446744073709551615": "", "big: 18446744073709551616": "line 1: /big: a number past what this key takes",
		"list: [-9223372036854775808]": "", "part: 18446744073709551616": "",
		"list: [-9223372036854775809]": "line 1: /list/0: a number past what this key takes",
	} {
		if want != "" && !strings.HasSuffix(want, "takes") {
			want += ": a number, where a whole number is read"
		}
		if want != "" {
			want = "has a value of the wrong type: " + want
		}
		for name, err := range map[string]error{
			"Decode":     yamlfile.Decode(parsed(t, text), new(doc)),
			"DecodeText": yamlfile.DecodeText([]byte(text), new(doc)),
		} {
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != want {
				t.Errorf("%s(%q) = %q, want %q", name, text, got, want)
			}
		}
	}
}

// own decodes its node itself.
type own string

func (o *own) UnmarshalYAML(n *yaml.Node) error { *o = own(n.Value); return nil }

// word is a number that is written as a text.
type word uint8

func (w *word) UnmarshalText([]byte) error { *w = 1; return nil }

type numbered struct {
	Byte   *uint8        `yaml:"byte,omitempty"`
	Int    int           `yaml:"int,omitempty"`
	Small  int8          `yaml:"small,omitempty"`
	Signed int16         `yaml:"signed,omitempty"`
	Long   int32         `yaml:"long,omitempty"`
	Part   float64       `yaml:"part,omitempty"`
	For    time.Duration `yaml:"for,omitempty"`
	Text   string        `yaml:"text,omitempty"`
	Word   word          `yaml:"word,omitempty"`
	Own    *own          `yaml:"own,omitempty"`
	Size   int64         `yaml:"size,omitempty"`
	Count  uint          `yaml:"count,omitempty"`
	Bytes  uint64        `yaml:"bytes,omitempty"`
	Many   *many         `yaml:"many,omitempty"`
	Nested `yaml:",inline"`
}

// many is a value of many values that reads its node itself.
type many struct {
	Int int `yaml:"int"`
}

func (m *many) UnmarshalYAML(*yaml.Node) error { return nil }

type Nested struct {
	List   []numbered        `yaml:"list,omitempty"`
	Bits   map[string]uint16 `yaml:"bits,omitempty"`
	Number uint32            `yaml:"number,omitempty"`
	Octets []uint8           `yaml:"octets,omitempty"`
}

func TestNumbers(t *testing.T) {
	misread := func(t *testing.T, text string) string {
		t.Helper()
		doc, err := yamlfile.New(yamlfile.Limits{Bytes: 1 << 10, Nodes: 100, Width: 10, Depth: 10}).Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if err = yamlfile.Numbers(reflect.TypeFor[numbered](), doc.Content[0], "/top"); err == nil {
			return ""
		}
		place, ok := errors.AsType[*fault.Error](err)
		if !ok || !errors.Is(err, yamlfile.ErrNumber) {
			t.Fatalf("%s: refused as %q", text, err)
		}
		return place.At
	}
	t.Run("the forms of a number", func(t *testing.T) {
		for _, form := range []string{"0", "8", "255", "0x8", "0x08", "0xFf", "99999999999999999999", `"010"`, "~", "x", "1:30",
			"[1]"} {
			if got := misread(t, "byte: "+form); got != "" {
				t.Errorf("%s is refused at %s", form, got)
			}
		}
		for _, form := range []string{"010", "00", "0o10", "0b1000", "1_0", "0x1_0", "+8", "-8", "8.0", "1e1", ".inf",
			"!!int '010'"} {
			if got := misread(t, "byte: "+form); got != "/top/byte" {
				t.Errorf("%s is refused at %q, want it refused at its place", form, got)
			}
		}
	})
	t.Run("the forms of one that may be below zero", func(t *testing.T) {
		for _, form := range []string{"0", "8", "-8", "0x8", "-0x10", `"-010"`, "--8"} {
			if got := misread(t, "signed: "+form); got != "" {
				t.Errorf("%s is refused at %s", form, got)
			}
		}
		for _, form := range []string{"010", "-010", "-0o10", "-0b1000", "-1_0", "+8", "-8.0", "1.5", "-.inf",
			"!!int '--8'"} {
			if got := misread(t, "signed: "+form); got != "/top/signed" {
				t.Errorf("%s is refused at %q, want it refused at its place", form, got)
			}
		}
	})
	t.Run("a document is read as its one value", func(t *testing.T) {
		doc, err := yamlfile.New(yamlfile.Limits{Bytes: 1 << 10, Nodes: 100, Width: 10, Depth: 10}).Parse([]byte("int: 010"))
		if err != nil {
			t.Fatal(err)
		}
		if err := yamlfile.Numbers(reflect.TypeFor[numbered](), doc, ""); !errors.Is(err, yamlfile.ErrNumber) {
			t.Errorf("Numbers = %v, want the number refused", err)
		}
	})
	t.Run("what has a number", func(t *testing.T) {
		for text, want := range map[string]string{
			"int: 010": "/top/int", "own: 010": "/top/own", "number: 010": "/top/number",
			"list: [{int: 8}, {list: [{byte: 010}]}]": "/top/list/1/list/0/byte", "bits: {a: 1, b: 010}": "/top/bits/b",
			"small: 010": "/top/small", "long: 010": "/top/long", "int: -8": "/top/int", "part: -1.50": "",
			"part: 010": "/top/part",
			"for: 010":  "", "text: 010": "", "word: 010": "", "own: 8": "", "other: 010": "",
			"byte: {int: 010}": "", "list: {int: 010}": "", "bits: [8, 010]": "", "octets: {a: 010}": "",
			"list: [[int, 010]]": "",
			"size: 010":          "/top/size", "count: 010": "/top/count", "bytes: 010": "/top/bytes", "size: -8": "",
			"size: 8": "", "many: {int: 010}": "", "many: 010": "",
			"{list: [8], int: 010}": "/top/int",
		} {
			if got := misread(t, text); got != want {
				t.Errorf("%s is refused at %q, want %q", text, got, want)
			}
		}
	})
}

// A directory's dotfiles are neither listed nor counted toward its bound, though a listing reads no more of them than a
// bound of its own.
func TestEntries(t *testing.T) {
	list := func(files, dots, most int) (int, error) {
		t.Helper()
		fsys := fstest.MapFS{}
		for i := range files {
			fsys["f"+strconv.Itoa(i)] = &fstest.MapFile{}
		}
		for i := range dots {
			fsys["."+strconv.Itoa(i)] = &fstest.MapFile{}
		}
		d, err := fsys.Open(".")
		if err != nil {
			t.Fatal(err)
		}
		es, err := yamlfile.Entries(d, most)
		return len(es), err
	}
	for _, c := range []struct {
		files, dots, most int
		refused           error
	}{
		{3, 4096, 3, nil},
		{600, 9, 600, nil},
		{4, 1, 3, yamlfile.ErrEntries},
		{0, 4096, 0, nil},
		{0, 4097, 0, yamlfile.ErrEntries},
	} {
		n, err := list(c.files, c.dots, c.most)
		if !errors.Is(err, c.refused) || err == nil && n != c.files {
			t.Errorf("%d files and %d dotfiles of at most %d: %d listed, %v; want %v", c.files, c.dots, c.most, n, err, c.refused)
		}
	}
	at, err := os.Open(t.TempDir()) // whose own order is not that of the names
	if err != nil {
		t.Fatal(err)
	}
	defer at.Close()
	for _, name := range []string{"b", "a.b", ".d", "a", "c", "B"} {
		if err := os.WriteFile(filepath.Join(at.Name(), name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		list func(fs.File, int) ([]fs.DirEntry, error)
		most int
		want string
	}{{yamlfile.Entries, 5, "B a a.b b c"}, {yamlfile.AllEntries, 6, ".d B a a.b b c"}, {yamlfile.AllEntries, 5, ""}} {
		if _, err := at.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		es, err := c.list(at, c.most)
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		if got := strings.Join(names, " "); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("at most %d entries: %q, %v; want %q", c.most, got, err, c.want)
		}
	}
	d, err := fstest.MapFS{"f": &fstest.MapFile{}}.Open("f")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := yamlfile.Entries(d, 1); !errors.Is(err, yamlfile.ErrRead) {
		t.Errorf("a file listed as a directory: %v, want ErrRead", err)
	}
}
