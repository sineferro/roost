// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"io/fs"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
	"go.yaml.in/yaml/v3"
)

// reader reads the tree within its limits. An error it returns names keys and lines of a file, and quotes no value of one.
type reader struct {
	fsys fs.FS
	y    *yamlfile.Reader
}

// maxDepth is the deepest a node of the tree lies below its document.
const maxDepth = 64

func (r *reader) bounded() *yamlfile.Reader {
	if r.y == nil {
		r.y = yamlfile.New(yamlfile.Limits{Bytes: maxFile, Files: maxFiles, Total: maxTotal, Nodes: maxNodes,
			Width: maxWidth, Depth: maxDepth, KeyWork: KeyWork()})
	}
	return r.y
}

// Reader reads files of a tree within the limits Load reads a tree in, each parsed by Parse.
func Reader() *yamlfile.Reader { return (&reader{}).bounded() }

// Parse parses data, one file of a tree read by y, a Reader: its nodes bounded before it is parsed, by a file's bound and
// by what is left of y's, then counted with the rest of y's.
func Parse(y *yamlfile.Reader, data []byte) (*yaml.Node, error) {
	doc, err := within(y).Parse(data)
	if err != nil {
		return nil, err
	}
	return doc, y.Walk(doc)
}

// within reads one file of a tree read by y.
func within(y *yamlfile.Reader) *yamlfile.Reader {
	l := y.Limits
	l.Nodes, l.KeyWork = min(maxFileNodes, y.NodesLeft()), KeyWork()
	return yamlfile.New(l)
}

// file reads one file; ok is false when it does not exist.
func (r *reader) file(name string) (data []byte, ok bool, err error) {
	data, err = r.bounded().File(r.fsys, name)
	if errors.Is(err, yamlfile.ErrMissing) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, said(name, err)
	}
	return data, true, nil
}

// fileError refuses one file of a tree. as is the reader's own kind of refusal, where the reader refused it.
type fileError struct {
	file string
	why  *fault.Error
	as   error
}

func (e *fileError) Error() string { return "platform: " + e.file + " " + e.why.Error() }

func (e *fileError) Unwrap() []error {
	if e.as == nil {
		return []error{e.why.Kind}
	}
	return []error{e.why.Kind, e.as}
}

// refusal is the refusal of file as is, with what of it is refused, which opens with its place where it has one.
func refusal(file string, is error, what string) error {
	return &fileError{file: file, why: fault.New(is, what)}
}

// refusedBy is the refusal of file for err, a check's of what the file holds, nil for none.
func refusedBy(file string, err error) error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*fault.Error); ok { //nolint:errorlint // a check returns it bare
		return &fileError{file: file, why: e}
	}
	return refusal(file, ErrMalformed, err.Error())
}

// lined is err with the line of the place it names, where it refuses a file of the tree.
func (r *reader) lined(err error) error {
	e, ok := errors.AsType[*fileError](err)
	if !ok || e.why.At == "" || e.why.Line > 0 {
		return err
	}
	data, readErr := yamlfile.New(yamlfile.Limits{Bytes: maxFile, Files: 1, Total: maxFile}).File(r.fsys, e.file)
	if readErr != nil {
		return err
	}
	return e.lined(data)
}

// lined is e with the line of its place in data, its file.
func (e *fileError) lined(data []byte) error {
	why, _ := errors.AsType[*fault.Error](yamlfile.Lined(e.why, data))
	return &fileError{e.file, why, e.as}
}

// said is a reader's refusal of the file name in the tree's words, and at the place it gives.
func said(name string, err error) error {
	why := fault.Error{Kind: err}
	if e, ok := errors.AsType[*fault.Error](err); ok {
		why = *e
	}
	e := &fileError{name, &why, why.Kind}
	is, says := ErrMalformed, why.Kind.Error()
	for kind, w := range words {
		if errors.Is(err, kind) {
			is, says = w.is, w.says
		}
	}
	why.Kind, why.Why = is, strings.Trim(says+": "+why.Why, ": ")
	return e
}

var words = map[error]struct {
	is   error
	says string
}{
	yamlfile.ErrRead:       {ErrRead, ""},
	yamlfile.ErrNotRegular: {ErrMalformed, "not a regular file"},
	yamlfile.ErrBytes:      {ErrTooLarge, ""},
	yamlfile.ErrFiles:      {ErrTooLarge, "too many files"},
	yamlfile.ErrTotal:      {ErrTooLarge, "the tree is too large"},
	yamlfile.ErrDocuments:  {ErrMalformed, "more than one document"},
	yamlfile.ErrNodes:      {ErrTooLarge, "too many nodes"},
	yamlfile.ErrWidth:      {ErrTooLarge, "a mapping or sequence too wide"},
	yamlfile.ErrKeyWork:    {ErrTooLarge, "a mapping or sequence too wide"},
	yamlfile.ErrDepth:      {ErrTooLarge, "nested too deep"},
	yamlfile.ErrAnchor:     {ErrMalformed, "an anchor"},
	yamlfile.ErrAlias:      {ErrMalformed, "an alias"},
	yamlfile.ErrMerge:      {ErrMalformed, "a merge key"},
	yamlfile.ErrTag:        {ErrMalformed, "a tag outside the core schema"},
	yamlfile.ErrDuplicate:  {ErrMalformed, "a key twice"},
	yamlfile.ErrVersion:    {ErrVersion, ""},
	yamlfile.ErrKind:       {ErrVersion, ""},
}

// decode reads name into v, a document of kind; a missing file is an error unless optional, and leaves v alone.
func (r *reader) decode(name, kind string, v any, optional bool) error {
	data, ok, err := r.file(name)
	if err != nil {
		return err
	}
	if !ok {
		if optional {
			return nil
		}
		return refusal(name, ErrMissing, "")
	}
	return r.document(name, kind, data, v)
}

// document reads data, the file name of the tree, into v, a document of kind, counting it against the tree's limits.
func (r *reader) document(name, kind string, data []byte, v any) error {
	y, tree := r.bounded(), (*yaml.Node)(nil)
	var refused error
	err := within(y).Document(data, kind, v, func(doc *yaml.Node) error {
		tree = doc
		if err := y.Walk(doc); err != nil {
			return err
		}
		refused = stated(name, kind, doc)
		return refused
	})
	switch {
	case refused != nil && errors.Is(err, refused):
		return refused.(*fileError).lined(data)
	case err != nil:
		return said(name, err)
	}
	if set, ok := v.(*ControllerSet); ok {
		set.IPMI.thresholdsStated(tree)
	}
	if e, ok := v.(*Emulation); ok {
		e.defaultReady(tree)
		e.lineOrder(tree)
		e.unnumberedADC(tree)
	}
	return nil
}

// stated refuses what a document of kind writes that the decoder would read as left out.
func stated(name, kind string, doc *yaml.Node) error {
	switch {
	case kind == "ControllerSet":
		if err := nulled(yamlfile.Below(doc, "capabilities")); err != nil {
			return said(name, err)
		}
		if err := yamlfile.NoNull(yamlfile.Below(doc, "ipmi"), "/ipmi"); err != nil {
			return said(name, err)
		}
	case kind == "FirmwareSteps" && unwritten(doc, "refusal"):
		return refusal(name, ErrMalformed, "/refusal: written null or empty")
	case kind == "Hardware":
		if at := cmp.Or(emptied(doc), hollow(yamlfile.Below(doc, "physics"), "/physics")); at != "" {
			return refusal(name, ErrMalformed, at+": a value written empty where leaving it out is the default")
		}
		for _, block := range []string{"enclosure", "limits", "health", "physics"} {
			if err := yamlfile.NoNull(yamlfile.Below(doc, block), "/"+block); err != nil {
				return said(name, err)
			}
		}
	case kind == "Placement":
		if at := unranged(doc); at != "" {
			return refusal(name, ErrMalformed, at+": left out")
		}
	}
	return nil
}

// unranged is the place of the first min or max that an entry of a placement document leaves out, which the decoder reads
// as 0; "" where each has both.
func unranged(doc *yaml.Node) string {
	entries := yamlfile.Below(doc, "entries")
	if entries == nil {
		return ""
	}
	for name, place := range yamlfile.Pairs(entries) {
		for _, key := range []string{"min", "max"} {
			if v := yamlfile.Below(place, key); place.Kind == yaml.MappingNode && (v == nil || yamlfile.IsNull(v)) {
				return "/entries/" + fault.Key(name.Value) + "/" + key
			}
		}
	}
	return ""
}

// emptied is the place at which a hardware document writes an empty string for a host's complete, noBoot, consolePort,
// startsWhile or resetWhenOff, a statechart's parent, a constraint's when or the enclosure's load or share, each of which reads
// as leaving it out; "" for none. The decoder cannot tell the two apart.
func emptied(doc *yaml.Node) string {
	for _, group := range []struct {
		at   []string
		keys []string
	}{{[]string{"hosts"}, []string{"complete", "noBoot", "consolePort", "startsWhile", "resetWhenOff"}},
		{[]string{"statechart"}, []string{"parent"}},
		{[]string{"power", "constraints"}, []string{"when"}}} {
		held := yamlfile.Below(doc, group.at...)
		if held == nil {
			continue
		}
		for name, item := range yamlfile.Pairs(held) {
			for _, key := range group.keys {
				if blank(yamlfile.Below(item, key)) {
					return "/" + strings.Join(group.at, "/") + "/" + fault.Key(name.Value) + "/" + key
				}
			}
		}
	}
	for _, key := range []string{"load", "share"} {
		if blank(yamlfile.Below(doc, "enclosure", key)) {
			return "/enclosure/" + key
		}
	}
	return ""
}

// hollow is the place of the first text, list or mapping at or below n, at at, that is written empty, "" for none. A part that is
// behind no mover says so with an empty list.
func hollow(n *yaml.Node, at string) string {
	switch {
	case n == nil:
		return ""
	case blank(n), n.Kind != yaml.ScalarNode && len(n.Content) == 0:
		return at
	case n.Kind == yaml.MappingNode:
		for key, v := range yamlfile.Pairs(n) {
			if key.Value == "behind" {
				continue
			}
			if at := hollow(v, at+"/"+fault.Key(key.Value)); at != "" {
				return at
			}
		}
	case n.Kind == yaml.SequenceNode:
		for i, v := range n.Content {
			if at := hollow(v, at+"/"+strconv.Itoa(i)); at != "" {
				return at
			}
		}
	}
	return ""
}

// blank says whether v is there and is an empty string.
func blank(v *yaml.Node) bool {
	return v != nil && v.Kind == yaml.ScalarNode && v.Tag == "!!str" && v.Value == ""
}

// updateLists are the keys of a firmware update whose values may be left out and are never empty.
var updateLists = [][]string{{"lock"}, {"requires"}, {"targetFirmware"}, {"phases", "activate", "resets"}}

// nulled refuses a capability named with a null value, which would read as not named, and a null in a surface's life or for
// one of a firmware update's lists, which would read as left out.
func nulled(caps *yaml.Node) error {
	if caps == nil {
		return nil
	}
	for name, v := range yamlfile.Pairs(caps) {
		at := "/capabilities/" + fault.Key(name.Value)
		if yamlfile.IsNull(v) || name.Value == "surface-life" {
			if err := yamlfile.NoNull(v, at); err != nil {
				return err
			}
			continue
		}
		if name.Value != "firmware-update" {
			continue
		}
		for _, list := range updateLists {
			if held := yamlfile.Below(v, list...); yamlfile.IsNull(held) {
				return yamlfile.NoNull(held, at+"/"+strings.Join(list, "/"))
			}
		}
	}
	return nil
}

// unwritten says whether a document gives key as a null or an empty string, which the decoder reads as leaving it out.
func unwritten(doc *yaml.Node, key string) bool {
	v := yamlfile.Below(doc, key)
	return v != nil && v.Kind == yaml.ScalarNode && (yamlfile.IsNull(v) || v.Value == "")
}

// Header opens every platform file.
type Header struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
}
