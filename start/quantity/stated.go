// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"encoding/json/jsontext"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/statekey"
)

// The bounds of stated rows together: the rows, the bytes a body keeps for them, the places rows bind in all, and the paths
// and pointers tried against their templates.
const maxRows, maxBodyBytes = 1 << 15, 16 << 20

const placeBound, tryBound = 1 << 16, 1 << 24

// template is a stated row parsed, its transform and form none where the row states none.
type template struct {
	path, pointer []binding.Segment
	source        []binding.Segment
	transform     binding.Transform
	form          binding.Form
}

// parse reads a stated row as a template, or says why it cannot.
func parse(r platform.StatedRow) (template, error) {
	t := template{transform: binding.Transform(r.Transform), form: binding.Form(r.Form)}
	if !r.Stated || t.transform != "" && !slices.Contains(binding.Transforms, t.transform) ||
		t.form != "" && !slices.Contains(binding.Forms, t.form) {
		return template{}, binding.ErrRow
	}
	at, err := binding.ParsePlace(r.At)
	if err != nil {
		return template{}, err
	}
	t.path, t.pointer = at.Path, at.Pointer
	t.source, err = binding.ParseSource(r.Source, at.Holes())
	return t, err
}

// Source is what a row shows: a machine key, or "c:<component>" for a component's presence, which is no machine
// key. A stated row's source names a quantity, "q:<name>", a component's presence, or another key of the machine's
// state, "<owner>.<name>": a region or a setting.
type Source string

// SourceOf is the source that shows k.
func SourceOf(k statekey.Key) Source { return Source(k) }

// Part is the component whose presence the source shows.
func (s Source) Part() (string, bool) { return strings.CutPrefix(string(s), binding.PartPrefix) }

// Key is the machine key the source names, and whether it names one.
func (s Source) Key() (statekey.Key, bool) {
	k, err := statekey.Parse(string(s))
	return k, err == nil
}

// match binds the segments of a template to those of a path or pointer, in bound, or says they do not match. A
// pointer's holes bind its text unescaped; sibling, for a pointer, reads a string member of the container a
// selector looks into.
func match(ts []binding.Segment, ps []string, bound map[string]string, sibling func(at int, prop string) (string, bool)) bool {
	if len(ts) != len(ps) {
		return false
	}
	for i, t := range ts {
		p := ps[i]
		var text string
		switch {
		case t.Selector:
			if strings.Trim(p, "0123456789") != "" || p == "" {
				return false
			}
			if v, ok := sibling(i, t.Prop); !ok || v != t.Value {
				return false
			}
			text = p
		case t.Hole == "":
			if p != t.Pre {
				return false
			}
			continue
		default:
			if len(p) < len(t.Pre)+len(t.Post) || !strings.HasPrefix(p, t.Pre) || !strings.HasSuffix(p, t.Post) {
				return false
			}
			text = p[len(t.Pre) : len(p)-len(t.Post)]
			if sibling != nil {
				text = jsondoc.Unescape(text)
			}
			if !t.Takes(text) {
				return false
			}
		}
		if was, ok := bound[t.Hole]; ok && was != text {
			return false
		}
		bound[t.Hole] = text
	}
	return true
}

// place is one scalar of a body as a stated row reads it: its pointer's segments, and a string's text.
type place struct {
	pointer string
	segs    []string
	text    string // a string's text, or any other literal as written
	str     bool
	kind    byte
}

// Pointers are the pointers of the scalars of body a stated row may bind, as Expand reads them: none of a body it binds
// nothing in, or reads past its bounds.
func Pointers(body []byte) []string {
	list, _, _ := readBody(body)
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.pointer
	}
	return out
}

// errShape is a body that is not JSON: it binds nothing.
var errShape = errors.New("not JSON")

// readBody is the scalars of body below its top. A body that is not JSON holds none; one over its bounds is
// binding.ErrTooLarge.
func readBody(body []byte) ([]place, map[string]place, error) {
	var list []place
	byPointer := map[string]place{}
	kept := 0
	err := jsondoc.VisitScalars(body, maxScalars, func(p []byte, kind byte, at jsondoc.Span) error {
		if len(p) == 0 {
			return nil
		}
		if kept += 2*len(p) + at.End - at.Start; kept > maxBodyBytes {
			return binding.ErrTooLarge
		}
		s := place{pointer: string(p), segs: strings.Split(string(p[1:]), "/"), kind: kind,
			text: string(body[at.Start:at.End])}
		if kind == '"' {
			u, err := jsontext.AppendUnquote(nil, body[at.Start:at.End])
			if err != nil {
				return errShape
			}
			s.text, s.str = string(u), true
		}
		list = append(list, s)
		byPointer[s.pointer] = s
		return nil
	})
	switch {
	case errors.Is(err, binding.ErrTooLarge) || errors.Is(err, jsondoc.ErrBound):
		return nil, nil, binding.ErrTooLarge
	case err != nil:
		return nil, nil, nil
	}
	return list, byPointer, nil
}

// StatedRow is a row a stated row made, the stated row's index, the scalar captured at its place, and whether the row marks
// its name shared.
type StatedRow struct {
	Row
	Index    int
	Captured Scalar
	Shared   bool
}

// Expand matches each stated row against the captured places of rs, scalars all, and gives the rows they make by
// place. A row's form is empty where the stated row states none.
func Expand(rs []Resource, rows []platform.StatedRow) (map[string]StatedRow, error) {
	if len(rows) > rowBound() {
		return nil, rowsOver{ErrManyRows}
	}
	out, _, err := walk(rs, rows, false)
	return out, err
}

// Literal says whether r binds one place: its path and its pointer hold no hole and no selector.
func Literal(r platform.StatedRow) bool {
	t, err := parse(r)
	return err == nil && t.literal()
}

func (t template) literal() bool {
	_, path := literalOf(t.path)
	_, pointer := literalOf(t.pointer)
	return path && pointer
}

// Room is how many more rows of one literal place each rows leave room for as a binding reads them over rs: the least
// of the rows left, the tries, two to such a row, and the places, one to it, that the rows of a pattern leave. A row
// that does not parse is left out, as the platform's loader refuses it first.
func Room(rs []Resource, rows []platform.StatedRow) int {
	var holed []platform.StatedRow
	literal := 0
	for _, r := range rows {
		switch t, err := parse(r); {
		case err != nil:
		case t.literal():
			literal++
		default:
			holed = append(holed, r)
		}
	}
	out, tries, err := walk(rs, holed, true)
	if err != nil {
		return 0
	}
	return min(RowsLeft(rows), (maxTries-tries)/2-literal, maxPlaces-len(out)-literal)
}

// Bound are the places rows, each a set's stated row, bind over rs, as a binding reads them, by the id a quantity at
// each has; a row that does not read, or binds a place another binds or none, binds none, and rows past the tries or
// places a binding reads within bind none at all.
func Bound(rs []Resource, rows []platform.StatedRow) map[string]bool {
	places := map[string]bool{}
	for at := range Bindings(rs, rows) {
		places[at] = true
	}
	return places
}

// Bindings are the places Bound gives, each with its row there, whose index is that of rows.
func Bindings(rs []Resource, rows []platform.StatedRow) map[string]StatedRow {
	var ok []platform.StatedRow
	var index []int
	for i, r := range rows {
		r.Stated = true
		if _, err := parse(r); err == nil {
			ok, index = append(ok, r), append(index, i)
		}
	}
	out, _, _ := walk(rs, ok, true) // past a bound, walk binds none
	for at, b := range out {
		b.Index = index[b.Index]
		out[at] = b
	}
	return out
}

// walk is Expand of rows, with the tries it took. Lax counts what the rows try and bind, leaving a row out where it
// binds a place another binds or none, or makes no row there.
func walk(rs []Resource, rows []platform.StatedRow, lax bool) (map[string]StatedRow, int, error) {
	if len(rows) == 0 {
		return nil, 0, nil
	}
	over := rowsOver{ErrManyTries}
	ts := make([]template, len(rows))
	for i, r := range rows {
		t, err := parse(r)
		if err != nil {
			return nil, 0, refused(i, err)
		}
		ts[i] = t
	}
	// A template whose path is literal is tried at that path alone, and one whose pointer is literal at that pointer
	// alone, so that a row of one place costs a try however many places the capture holds.
	byLiteral, holed := map[string][]int{}, []int(nil)
	for i, t := range ts {
		if at, ok := literalOf(t.path); ok && literalIndex {
			byLiteral["/"+at] = append(byLiteral["/"+at], i)
		} else {
			holed = append(holed, i)
		}
	}
	byPath := slices.SortedFunc(slices.Values(rs), func(x, y Resource) int { return strings.Compare(x.Path, y.Path) })
	out := map[string]StatedRow{}
	matched := make([]bool, len(ts))
	tries := 0
	for _, r := range byPath {
		segs := strings.Split(strings.TrimPrefix(r.Path, "/"), "/")
		var list []place
		var byPointer map[string]place
		var byPtr map[string][]int
		read := false
		for _, i := range slices.Sorted(slices.Values(append(slices.Clone(byLiteral[r.Path]), holed...))) {
			t := ts[i]
			if tries++; tries > maxTries {
				return nil, 0, over
			}
			bound := map[string]string{}
			if !strings.HasPrefix(r.Path, "/") || !match(t.path, segs, bound, nil) {
				continue
			}
			if !read {
				var err error
				bodyRead()
				if list, byPointer, err = readBody(r.Body); err != nil {
					return nil, 0, refused(i, err)
				}
				read = true
			}
			tried := list
			if p, ok := literalOf(t.pointer); ok && literalIndex {
				if byPtr == nil {
					byPtr = map[string][]int{}
					for j, s := range list {
						byPtr[s.pointer] = append(byPtr[s.pointer], j)
					}
				}
				tried = nil
				for _, j := range byPtr["/"+p] {
					tried = append(tried, list[j])
				}
			}
			for _, s := range tried {
				if tries++; tries > maxTries {
					return nil, 0, over
				}
				at := maps.Clone(bound)
				sibling := func(n int, prop string) (string, bool) {
					m, ok := byPointer["/"+strings.Join(s.segs[:n+1], "/")+"/"+prop]
					return m.text, ok && m.str
				}
				if !match(t.pointer, s.segs, at, sibling) {
					continue
				}
				row, err := t.row(r, s.pointer, at)
				_, dup := out[row.Place()]
				switch {
				case lax && (err != nil || dup):
					continue
				case err != nil:
					return nil, 0, refused(i, err)
				case dup:
					return nil, 0, refused(i, ErrConflict)
				case len(out) >= maxPlaces:
					return nil, 0, rowsOver{ErrManyPlaces}
				}
				out[row.Place()], matched[i] = StatedRow{row, i, Scalar{s.kind, s.text}, rows[i].Shared}, true
			}
		}
	}
	if i := slices.Index(matched, false); i >= 0 && !lax {
		return nil, 0, refused(i, ErrUnplaced)
	}
	return out, tries, nil
}

// literalOf is the text of segments that hold no hole and no selector, joined by slashes, and whether they hold none.
func literalOf(segs []binding.Segment) (string, bool) {
	parts := make([]string, len(segs))
	for i, s := range segs {
		if s.Hole != "" || s.Selector {
			return "", false
		}
		parts[i] = s.Pre
	}
	return strings.Join(parts, "/"), true
}

// row is the row t makes at pointer of r, its holes bound.
func (t template) row(r Resource, pointer string, bound map[string]string) (Row, error) {
	var src strings.Builder
	for _, s := range t.source {
		if s.Hole != "" && !statekey.IsHoleText(bound[s.Hole]) {
			return Row{}, binding.ErrRow
		}
		src.WriteString(s.Pre)
		src.WriteString(bound[s.Hole])
		if src.Len() > binding.MaxText {
			return Row{}, binding.ErrTooLarge
		}
	}
	if !binding.IsSource(src.String()) {
		return Row{}, binding.ErrRow
	}
	return Row{Path: r.Path, Pointer: pointer, Controller: r.Controller, Rule: StatedRule, Source: Source(src.String()),
		Form: t.form, Transform: t.transform}, nil
}
