// SPDX-License-Identifier: BSD-3-Clause

package yamlfile

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/fault"
)

// The kinds of refusal.
var (
	ErrMissing      = errors.New("is missing")
	ErrEntries      = errors.New("holds more entries than allowed")
	ErrRead         = errors.New("cannot be read")
	ErrNotRegular   = errors.New("is not a regular file")
	ErrBytes        = errors.New("is over the byte limit")
	ErrFiles        = errors.New("is a file over the file limit")
	ErrTotal        = errors.New("takes the files over their byte limit")
	ErrSyntax       = errors.New("is not YAML")
	ErrEmpty        = errors.New("holds no document")
	ErrDocuments    = errors.New("holds more than one document")
	ErrNodes        = errors.New("takes the nodes over their limit")
	ErrWidth        = errors.New("has a mapping or sequence too wide")
	ErrDepth        = errors.New("is nested too deep")
	ErrKeyWork      = errors.New("takes the wide mappings over their limit")
	ErrAnchor       = errors.New("has an anchor")
	ErrAlias        = errors.New("has an alias")
	ErrMerge        = errors.New("has a merge key")
	ErrTag          = errors.New("has a tag outside the core schema")
	ErrUnknownField = errors.New("has an unknown field")
	ErrType         = errors.New("has a value of the wrong type")
	ErrVersion      = errors.New("has an unknown version")
	ErrKind         = errors.New("is of another kind")
	ErrDuplicate    = errors.New("has a key twice")
)

// Limits bound one reader. Files, Total, Nodes and KeyWork are shared by everything it reads.
type Limits struct {
	Bytes, Files, Total int // bytes per file, files, bytes in all
	Nodes, Width, Depth int // nodes in all (each document node counts), entries in one mapping or sequence, nesting
	KeyWork             int // the squared widths of the mappings wider than smallMap, in all
}

// smallMap is the width under which a mapping's duplicate-key check is cheap enough to leave unbudgeted.
const smallMap = 256

// Reader reads within its limits; it is not safe for concurrent use.
type Reader struct {
	Limits
	files, bytes, nodes, keyWork int
}

// NodesLeft is how many nodes the reader may still count.
func (r *Reader) NodesLeft() int { return r.Nodes - r.nodes }

// New returns a reader that has read nothing yet.
func New(l Limits) *Reader { return &Reader{Limits: l} }

// File reads name from fsys. It is checked to be a regular file before it is opened, so a FIFO or device does not
// block the open, and again once open, so one swapped in between is not read. A FIFO swapped in between the two
// checks still blocks the open: fs.FS cannot open without blocking. An fsys that cannot stat without opening is
// refused, since its stat would block where the check is meant to.
func (r *Reader) File(fsys fs.FS, name string) ([]byte, error) {
	sf, ok := fsys.(fs.StatFS)
	if !ok {
		return nil, ErrRead
	}
	fi, err := sf.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, ErrRead
	}
	if !fi.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	if r.files++; r.files > r.Files {
		return nil, ErrFiles
	}
	f, err := fsys.Open(name)
	if err != nil {
		return nil, ErrRead
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	data, err := readMost(f, r.Bytes)
	if err != nil {
		return nil, err
	}
	if r.bytes += len(data); r.bytes > r.Total {
		return nil, ErrTotal
	}
	return data, nil
}

// ReadFile reads the regular file at path, refusing one over most bytes without reading past them. It opens without
// blocking, so a FIFO is refused rather than waited on.
func ReadFile(path string, most int) ([]byte, error) {
	data, err := atrest.ReadFile(path, int64(most))
	switch {
	case errors.Is(err, atrest.ErrNotRegular):
		return nil, ErrNotRegular
	case errors.Is(err, atrest.ErrLimit):
		return nil, ErrBytes
	case err != nil:
		return nil, ErrRead
	}
	return data, nil
}

func readMost(f io.Reader, most int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, int64(most)+1))
	if err != nil {
		return nil, ErrRead
	}
	if len(data) > most {
		return nil, ErrBytes
	}
	return data, nil
}

// Parse reads exactly one document as a node tree within the limits. A text whose structure alone could hold more nodes
// than the reader has left of its limit is refused before the parser builds any: the parser has no way to stop partway,
// and a tree built only to be refused costs hundreds of bytes a node.
func (r *Reader) Parse(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := r.one(data, &doc); err != nil {
		return nil, err
	}
	if err := r.Walk(&doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// one gives v, which takes any document, the one that data holds.
func (r *Reader) one(data []byte, v any) error {
	if len(data) > r.Bytes {
		return ErrBytes
	}
	if most(data) > r.NodesLeft() {
		return ErrNodes
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); errors.Is(err, io.EOF) {
		return ErrEmpty
	} else if err != nil {
		return syntax(data, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return ErrDocuments
	}
	return nil
}

// Charge counts nodes that another reader counted, as it read a file within its own limits.
func (r *Reader) Charge(nodes int) error {
	if r.nodes += nodes; r.nodes > r.Nodes {
		return ErrNodes
	}
	return nil
}

// ends are the bytes after which a token may start.
var ends = func() (t [256]bool) {
	for _, c := range []byte(" \t\r\n,[]{}?:\"'") {
		t[c] = true
	}
	return t
}()

// Work is the key work of a mapping of width entries, as a reader tallies it.
func Work(width int) int {
	if width > smallMap {
		return width * width
	}
	return 0
}

// Most is the most nodes data may parse to, as a reader counts them before it parses.
func Most(data []byte) int { return most(data) }

// most is at least the nodes the parser builds of data, every document's counted. A node other than a document and its
// root follows a byte that introduces it: a key and its value follow a ':', a '?', a '{' or a ',' (two, for a key
// whose value is left empty); an entry a '-' or a '['. A second document starts at '---' or after '...' at the start of
// a line, with its root. Each byte is taken as such wherever it stands, in a scalar or a comment too, which only counts
// more, except where the parser cannot take it so: a ':' inside a plain scalar, followed by no blank and not at the
// start of a token, and a '-' followed by no blank. A token may also start after the first character of a line: while
// its buffer starts with a byte order mark, the parser skips a line's first character, whatever it is. A text in UTF-16
// is counted by its characters, as the parser reads it.
func most(data []byte) int {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		data = narrowed(data)
	}
	blank := func(i int) bool { return i >= len(data) || data[i] == ' ' || data[i] == '\t' || breakAt(data, i) }
	lineStart := func(i int) bool { return i == 0 || breakBefore(data, i) || data[i-1] == 0xbf }
	starts := func(lead, i int) bool {
		return lead == i || data[lead] == '*' || data[lead] == '&' || data[lead] == '!'
	}
	n, lead, skipped, second := 2, 0, 0, -1
	for i, c := range data {
		// lead is where the token holding i starts: a ':' in a plain scalar does not start one, but one after an alias,
		// an anchor or a tag may. skipped is where it starts if the parser skipped the line's first character.
		if i > 0 && (ends[data[i-1]] || breakBefore(data, i)) {
			lead, skipped = i, i
		}
		if i == second {
			skipped = i
		}
		if i == 0 || breakBefore(data, i) || i == len(bom) && bytes.HasPrefix(data, bom) {
			_, w := utf8.DecodeRune(data[i:])
			second = i + w
		}
		switch c {
		case ':':
			if blank(i+1) || starts(lead, i) || starts(skipped, i) {
				n += 2
			}
		case ',', '{', '?':
			n += 2
		case '[':
			n++
		case '-':
			if blank(i + 1) {
				n++
			}
			if lineStart(i) && bytes.HasPrefix(data[i:], []byte("---")) {
				n += 2
			}
		case '.':
			if lineStart(i) && bytes.HasPrefix(data[i:], []byte("...")) {
				n += 2
			}
		}
	}
	return n
}

// bom is a byte order mark in UTF-8.
var bom = []byte("\ufeff")

// The breaks the parser takes beside CR and LF: NEL, LS and PS.
var nel, ls, ps = []byte("\u0085"), []byte("\u2028"), []byte("\u2029")

// breakAt says whether a line break starts at i.
func breakAt(data []byte, i int) bool {
	if i >= len(data) {
		return false
	}
	if c := data[i]; c < utf8.RuneSelf {
		return c == '\n' || c == '\r'
	}
	rest := data[i:]
	return bytes.HasPrefix(rest, nel) || bytes.HasPrefix(rest, ls) || bytes.HasPrefix(rest, ps)
}

// breakBefore says whether a line break ends just before i.
func breakBefore(data []byte, i int) bool {
	if i == 0 {
		return false
	}
	if c := data[i-1]; c < utf8.RuneSelf {
		return c == '\n' || c == '\r'
	}
	head := data[:i]
	return bytes.HasSuffix(head, nel) || bytes.HasSuffix(head, ls) || bytes.HasSuffix(head, ps)
}

// narrowed is a text in UTF-16, after its byte order mark, a byte for each of its characters: the unit where it is
// ASCII, a line feed where it is a break, and a byte that introduces no node where it is anything else. A low surrogate
// is dropped, so a pair makes one byte; the parser refuses one that follows no high surrogate.
func narrowed(data []byte) []byte {
	big := data[0] == 0xfe
	out := make([]byte, 0, len(data)/2)
	for i := 2; i+1 < len(data); i += 2 {
		u := uint16(data[i]) | uint16(data[i+1])<<8
		if big {
			u = uint16(data[i])<<8 | uint16(data[i+1])
		}
		switch {
		case u == 0x85 || u == 0x2028 || u == 0x2029:
			out = append(out, '\n')
		case u < 0x80:
			out = append(out, byte(u))
		case u >= 0xdc00 && u <= 0xdfff:
		default:
			out = append(out, 'x')
		}
	}
	return out
}

// Walk counts a tree against the limits and budgets, as Parse does; a tree built from parsed ones, such as a merge,
// is walked before it is decoded. The decoder compares each pair of a mapping's keys, spending an error on every
// equal pair, so a key twice is refused here and the squares of the wide mappings' widths share a budget. An alias
// is refused at once; an anchor, merge key or tag only once the rest of the tree is in bounds, so an alias is never
// reported as its anchor.
func (r *Reader) Walk(doc *yaml.Node) error {
	type at struct {
		n     *yaml.Node
		depth int
	}
	var later error
	for stack := []at{{doc, 0}}; len(stack) > 0; {
		n, depth := stack[len(stack)-1].n, stack[len(stack)-1].depth
		stack = stack[:len(stack)-1]
		if err := r.count(n.Kind, len(n.Content), depth); errors.Is(err, ErrWidth) || errors.Is(err, ErrDepth) {
			return placed(err, doc, n, r.past(err, n))
		} else if err != nil {
			return err
		}
		if k := twice(n); k != nil {
			return placed(ErrDuplicate, doc, k, "")
		}
		if n.Kind == yaml.AliasNode {
			return placed(ErrAlias, doc, n, "")
		}
		if later == nil {
			if err := strict(n); err != nil {
				later = placed(err, doc, n, "")
			}
		}
		for _, c := range n.Content {
			stack = append(stack, at{c, depth + 1})
		}
	}
	return later
}

// past says which bound the node n goes past, refused as err.
func (r *Reader) past(err error, n *yaml.Node) string {
	if errors.Is(err, ErrDepth) {
		return fmt.Sprintf("at most %d levels are allowed", r.Depth)
	}
	held := len(n.Content)
	if n.Kind == yaml.MappingNode {
		held /= 2
	}
	return fmt.Sprintf("%d entries, where at most %d are allowed", held, r.Width)
}

// count counts one node against the limits and budgets, of kind, holding held nodes, at depth.
func (r *Reader) count(kind yaml.Kind, held, depth int) error {
	if r.nodes++; r.nodes > r.Nodes {
		return ErrNodes
	}
	if depth > r.Depth {
		return ErrDepth
	}
	if kind == yaml.MappingNode {
		held /= 2
		r.keyWork += Work(held)
	}
	if held > r.Width {
		return ErrWidth
	}
	if r.keyWork > r.KeyWork {
		return ErrKeyWork
	}
	return nil
}

// Pairs are the keys and values of the mapping node n, in the order written.
func Pairs(n *yaml.Node) iter.Seq2[*yaml.Node, *yaml.Node] {
	return func(yield func(k, v *yaml.Node) bool) {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !yield(n.Content[i], n.Content[i+1]) {
				return
			}
		}
	}
}

// Below is the value at the keys, each in the mapping that the one before it holds, or nil. n may be a document, whose
// one value is read, or nil.
func Below(n *yaml.Node, keys ...string) *yaml.Node {
	if n != nil && n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	for _, key := range keys {
		if n == nil {
			return nil
		}
		var v *yaml.Node
		for k, held := range Pairs(n) {
			if k.Value == key {
				v = held
			}
		}
		n = v
	}
	return n
}

// twice is the first key of a mapping that it holds already, compared as the decoder compares them; nil where there is none.
func twice(n *yaml.Node) *yaml.Node {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	type key struct {
		kind  yaml.Kind
		value string
	}
	seen := make(map[key]bool, len(n.Content)/2)
	for i := 0; i < len(n.Content); i += 2 {
		k := key{n.Content[i].Kind, n.Content[i].Value}
		if seen[k] {
			return n.Content[i]
		}
		seen[k] = true
	}
	return nil
}

// anyTwice refuses a tree with a mapping anywhere that holds a key twice.
func anyTwice(doc *yaml.Node) error {
	for stack := []*yaml.Node{doc}; len(stack) > 0; {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if k := twice(n); k != nil {
			return placed(ErrDuplicate, doc, k, "")
		}
		stack = append(stack, n.Content...)
	}
	return nil
}

// strict refuses an anchor, a merge key and a tag outside the core schema.
func strict(n *yaml.Node) error {
	if n.Anchor != "" {
		return ErrAnchor
	}
	switch n.ShortTag() {
	case "", "!!null", "!!bool", "!!int", "!!float", "!!str", "!!timestamp", "!!seq", "!!map":
		return nil
	case "!!merge":
		return ErrMerge
	}
	return ErrTag
}

// Merge applies a JSON Merge Patch to a node tree: a null removes a member, a mapping merges, anything else
// replaces. Keys match by their scalar text; a mapping merged wider than width is refused. The result shares the
// nodes it does not change with target and patch. A patch mapping that whole takes, at any depth, replaces its target
// instead of merging into it.
func Merge(target, patch *yaml.Node, width int, whole func(*yaml.Node) bool) (*yaml.Node, error) {
	if patch.Kind != yaml.MappingNode || whole(patch) {
		return patch, nil
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if target != nil && target.Kind == yaml.MappingNode {
		cp := *target
		cp.Content = slices.Clone(target.Content)
		out = &cp
	}
	// The keys are indexed and the width bounded at each merge, so many patches merging into one mapping cost their
	// sizes, not their product.
	at := map[string]int{}
	for x := 0; x+1 < len(out.Content); x += 2 {
		if n := out.Content[x]; n.Kind == yaml.ScalarNode {
			at[n.Value] = x
		}
	}
	gone := false
	for i := 0; i+1 < len(patch.Content); i += 2 {
		k, v := patch.Content[i], patch.Content[i+1]
		if k.Kind != yaml.ScalarNode {
			return nil, ErrType
		}
		j, ok := at[k.Value]
		if v.Kind == yaml.ScalarNode && v.Tag == "!!null" {
			if ok {
				out.Content[j], gone = nil, true
				delete(at, k.Value)
			}
			continue
		}
		var old *yaml.Node
		if ok {
			old = out.Content[j+1]
		}
		merged, err := Merge(old, v, width, whole)
		if err != nil {
			return nil, err
		}
		if ok {
			out.Content[j+1] = merged
		} else {
			at[k.Value] = len(out.Content)
			out.Content = append(out.Content, k, merged)
		}
	}
	if gone {
		kept := out.Content[:0]
		for x := 0; x+1 < len(out.Content); x += 2 {
			if out.Content[x] != nil {
				kept = append(kept, out.Content[x], out.Content[x+1])
			}
		}
		out.Content = kept
	}
	if len(out.Content)/2 > width {
		return nil, ErrWidth
	}
	return out, nil
}

// Decode decodes doc, a tree with no text of its own such as a merge, into v, refusing a field v does not have. A key
// twice is refused before the decoder sees it, and a number that is not whole where a whole one is read. The decoder
// refuses unknown fields only when it reads text, so the tree is written out and read again, at about two kilobytes a
// node: callers bound what they decode by its bytes and nodes. A value left empty is written out as the null it reads as,
// not as the empty string the writer would make of it, so that a tree means here what its text means to DecodeText.
func Decode(doc *yaml.Node, v any) error {
	if err := anyTwice(doc); err != nil {
		return err
	}
	t := reflect.TypeOf(v).Elem()
	if err := cut(t, doc); err != nil {
		return err
	}
	data, err := yaml.Marshal(nulled(doc))
	if err != nil {
		return ErrType
	}
	return refusal(decodeText(data, v), t, doc)
}

// nulled is doc with each null left empty written as null, copied where it holds one: the writer writes an empty null
// in a flow mapping as the empty string.
func nulled(doc *yaml.Node) *yaml.Node {
	empty := func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Value == "" && n.ShortTag() == "!!null" }
	var holds func(n *yaml.Node) bool
	holds = func(n *yaml.Node) bool { return empty(n) || slices.ContainsFunc(n.Content, holds) }
	if !holds(doc) {
		return doc
	}
	var copied func(n *yaml.Node) *yaml.Node
	copied = func(n *yaml.Node) *yaml.Node {
		out := *n
		if empty(n) {
			out.Value = "null"
		}
		out.Content = make([]*yaml.Node, len(n.Content))
		for i, c := range n.Content {
			out.Content[i] = copied(c)
		}
		return &out
	}
	return copied(doc)
}

// DecodeText decodes data into v, refusing what Decode refuses in a tree but from the text itself, at a few hundred bytes a
// node. data must be text Parse has read, which bounds it and refuses a key twice.
func DecodeText(data []byte, v any) error {
	t := reflect.TypeOf(v).Elem()
	d := document{read: func(doc *yaml.Node, decode func(any) error) error {
		if err := cut(t, doc); err != nil {
			return err
		}
		return refusal(decode(v), t, doc)
	}}
	err := decodeText(data, &d)
	if !d.done && err != nil {
		// The decoder shows a root tagged as a null to no one, and may refuse one that is not empty.
		var doc yaml.Node
		if yaml.Unmarshal(data, &doc) != nil {
			return ErrType
		}
		return refusal(decodeText(data, v), t, &doc)
	}
	return cmp.Or(err, d.err)
}

// decodeText decodes one document of text into v, refusing a field v does not have, in the decoder's own words.
func decodeText(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	// A root left empty is written out as no document at all, which decodes as nothing, as the null it is.
	if err := dec.Decode(v); !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

var (
	whole    = regexp.MustCompile(`^(0|[1-9][0-9]*|0x[0-9a-fA-F]+)$`)
	decimals = regexp.MustCompile(`^(0|[1-9][0-9]*)?(\.[0-9]*)?([eE][-+]?[0-9]+)?$`)
)

// Whole is the whole number from zero up that n writes, in decimal digits with no zero before them or as 0x and hexadecimal
// digits, and the greatest int for one past that. The other forms that YAML has are none, as some of them are another number to
// a reader: 010 is 8.
func Whole(n *yaml.Node) (int, bool) {
	if !whole.MatchString(n.Value) {
		return 0, false
	}
	i, err := strconv.ParseInt(n.Value, 0, strconv.IntSize)
	if err != nil {
		return math.MaxInt, true
	}
	return int(i), true
}

// APIVersion is the one version every file of a roost, and the built-in rule files and baselines, are written at.
const APIVersion = "roost/v1"

// oldAPIVersion is the same format by the name it had when tyto alone wrote it. A file of either name reads the same.
const oldAPIVersion = "tyto/v1"

// header refuses a document that is not of kind at APIVersion.
func header(doc *yaml.Node, kind string) error {
	if err := anyTwice(doc); err != nil {
		return err
	}
	root := Below(doc)
	if root.Kind != yaml.MappingNode && !IsNull(root) {
		return placed(ErrType, doc, root, found(root)+", where a mapping of keys to values is read")
	}
	for _, h := range []struct {
		key, is string
		refused error
	}{{"apiVersion", APIVersion, ErrVersion}, {"kind", kind, ErrKind}} {
		v := Below(root, h.key)
		switch {
		case v == nil || IsNull(v):
			return &fault.Error{Kind: h.refused, At: "/" + h.key, Why: "left out, where " + h.is + " is read"}
		case v.Kind != yaml.ScalarNode:
			return placed(ErrType, doc, v, found(v)+", where "+h.is+" is read")
		case v.Value != h.is && (h.key != "apiVersion" || v.Value != oldAPIVersion):
			why := "not " + h.is + ", which is read here"
			if h.key == "apiVersion" {
				why += "; a later release may read it"
			}
			return placed(h.refused, doc, v, why)
		}
	}
	return nil
}

// maxDotfiles is the most dotfiles a listing reads past, beyond the entries it takes.
const maxDotfiles = 4096

// Entries is every entry of the directory d but its dotfiles, in byte order of their names, and at most most of them. More of
// them is ErrEntries, as is a directory too full of dotfiles to read through; a d that does not list is ErrRead.
func Entries(d fs.File, most int) ([]fs.DirEntry, error) {
	return list(d, most, most+maxDotfiles, func(e fs.DirEntry) bool { return !strings.HasPrefix(e.Name(), ".") })
}

// AllEntries is Entries with the dotfiles, which count as any other.
func AllEntries(d fs.File, most int) ([]fs.DirEntry, error) {
	return list(d, most, most, func(fs.DirEntry) bool { return true })
}

// list is the entries of d that take says, at most most of them, of at most all read.
func list(d fs.File, most, all int, take func(fs.DirEntry) bool) ([]fs.DirEntry, error) {
	rd, ok := d.(fs.ReadDirFile)
	if !ok {
		return nil, ErrRead
	}
	var out []fs.DirEntry
	for read := 0; ; {
		es, err := rd.ReadDir(256)
		read += len(es)
		for _, e := range es {
			if take(e) {
				out = append(out, e)
			}
		}
		switch {
		case err != nil && !errors.Is(err, io.EOF):
			return nil, ErrRead
		case len(out) > most || read > all:
			return nil, ErrEntries
		case err != nil:
			slices.SortFunc(out, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
			return out, nil
		}
	}
}

// Duration is a length of time written as Go writes one: 31s, 5m, 1h.
type Duration time.Duration

// UnmarshalYAML reads a duration in a string.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	s, ok := Text(n)
	if !ok {
		return ErrType
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return ErrType
	}
	*d = Duration(v)
	return nil
}

// Text is a string scalar's text, written as a YAML string, not a number, a bool or null.
func Text(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		return "", false
	}
	return n.Value, true
}

// Document reads data, one file of kind, into v: its tree is held to the limits as Parse holds it, its version, its kind and
// its numbers are checked, a null item of a list or value of a map is refused where the decoder would drop it, and look, when
// given, is shown it and may refuse it; only then is it decoded, a field v does not have refused. A refusal that has a place
// in the document names its line, its place and what was read there, and quotes no value. The text is parsed once, and v
// may hold parts of the tree that look is shown.
func (r *Reader) Document(data []byte, kind string, v any, look func(doc *yaml.Node) error) error {
	d := document{read: func(doc *yaml.Node, decode func(any) error) error {
		if err := r.Walk(doc); err != nil {
			return err
		}
		if err := header(doc, kind); err != nil {
			return err
		}
		t := reflect.TypeOf(v).Elem()
		if err := Numbers(t, doc, ""); err != nil {
			return err
		}
		if err := Nulls(t, Below(doc), ""); err != nil {
			return err
		}
		if look != nil {
			if err := look(doc); err != nil {
				return err
			}
		}
		if err := cut(t, doc); err != nil {
			return err
		}
		return refusal(decode(v), t, doc)
	}}
	err := r.one(data, &d)
	if !d.done && (err == nil || errors.Is(err, ErrSyntax)) {
		// The decoder shows a root tagged as a null to no one, and may refuse one that is not empty.
		_, err = r.Parse(data)
		return cmp.Or(err, error(&fault.Error{Kind: ErrVersion, At: "/apiVersion", Why: "left out, where " + APIVersion +
			" is read"}))
	}
	return cmp.Or(err, d.err)
}

// document is what the decoder is given for a whole document, to be shown its tree and then decode that same tree. A method of
// this older form is given the decoder itself, which goes on refusing unknown fields; one that is given a node would have to
// start another, which takes them.
type document struct {
	read func(doc *yaml.Node, decode func(any) error) error
	err  error
	done bool
}

func (d *document) UnmarshalYAML(decode func(any) error) error {
	d.done = true
	var root node
	if err := decode(&root); err != nil {
		return err
	}
	d.err = d.read(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root.Node}}, decode)
	return nil
}

// node is a node as the decoder holds it, not a copy.
type node struct{ *yaml.Node }

func (n *node) UnmarshalYAML(is *yaml.Node) error {
	n.Node = is
	return nil
}
