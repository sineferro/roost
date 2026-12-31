// SPDX-License-Identifier: BSD-3-Clause

package variables

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"

	"github.com/sineferro/libhootl/redact/replace"
)

// Version is that of the maps this build writes and reads.
const Version = 1

const (
	// maxMap is the most bytes of a map, and maxLine of one line of it.
	maxMap  = 1 << 30
	maxLine = 1 << 20
)

// The refusals of a map.
var (
	ErrMap     = errors.New("the map is damaged or cut off")
	ErrVersion = errors.New("the map is of a version that this build does not read; a later release may")
)

// Map is what a sanitized output's stand-ins are and where they stand.
type Map struct {
	Variables []Variable
	Files     []File
}

// Variable is one value of the output that a caller may set.
type Variable struct {
	Name  string `json:"variable"`
	Kind  Kind   `json:"kind"`
	Value string `json:"value"` // what stands in the output
	// From is the variable that this one follows from while it is not set: the MAC address of an IPv6 address, or the serial
	// number that a host name ends in.
	From string `json:"from,omitzero"`
	Rule
}

// File is a file of the output with its places, in order. The Value of a place is the index of its variable, or -1 of one that
// is hidden.
type File struct {
	Name   string
	Places []replace.Found
	Certs  []Cert
}

// Cert is a certificate that stands in a file as PEM text: where, the number of the certificate, and how its lines are broken.
type Cert struct {
	Start, End int
	Number     int
	Break      string
}

type header struct {
	Map int `json:"sanitizeMap"`
	// Variables and Places are how many lines follow, by which a map that was cut off is told.
	Variables int `json:"variables"`
	Places    int `json:"places"`
}

// place is the line of a place.
type place struct {
	In       string   `json:"in"`
	At       [2]int   `json:"at"`
	Is       string   `json:"is,omitzero"`
	Hidden   bool     `json:"hidden,omitzero"`
	Cert     int      `json:"certificate,omitzero"`
	Break    string   `json:"break,omitzero"`
	Notation string   `json:"notation,omitzero"`
	Case     string   `json:"case,omitzero"`
	Derived  string   `json:"derived,omitzero"`
	Escapes  []escape `json:"escapes,omitzero"`
	Base64   []packed `json:"base64,omitzero"` // the innermost first
}

type escape struct {
	For   string `json:"for"`
	Signs string `json:"signs,omitzero"`
	Lower bool   `json:"lower,omitzero"`
}

type packed struct {
	At      [2]int   `json:"at"`
	URL     bool     `json:"url,omitzero"`
	Bare    bool     `json:"bare,omitzero"`
	Width   int      `json:"width,omitzero"`
	Break   string   `json:"break,omitzero"`
	Escapes []escape `json:"escapes,omitzero"`
}

var (
	cases    = []string{"", "lower", "upper"}
	deriving = []string{"", "eui64", "eui64-local", "guid-0300", "guid-ffff"}
	codes    = []string{"", "path", "query", "json", "html"}
)

// Write writes m, a line for each variable and each place.
func (m *Map) Write(w io.Writer) error {
	b := bufio.NewWriter(w)
	h := header{Map: Version, Variables: len(m.Variables)}
	for _, f := range m.Files {
		h.Places += len(f.Places) + len(f.Certs)
	}
	line := func(v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = b.Write(append(data, '\n'))
		return err
	}
	if err := line(h); err != nil {
		return err
	}
	for _, v := range m.Variables {
		if err := line(v); err != nil {
			return err
		}
	}
	for _, f := range m.Files {
		for _, p := range f.Places {
			if err := line(m.place(f.Name, p)); err != nil {
				return err
			}
		}
		for _, c := range f.Certs {
			if err := line(place{In: f.Name, At: [2]int{c.Start, c.End}, Cert: c.Number, Break: c.Break}); err != nil {
				return err
			}
		}
	}
	return b.Flush()
}

func (m *Map) place(in string, p replace.Found) place {
	out := place{In: in, At: [2]int{p.Start, p.End}, Notation: p.Form.Notation, Case: cases[p.Form.Case],
		Derived: deriving[p.Form.Derived], Escapes: escapesOf(p.Form.Escapes)}
	if out.Hidden = p.Value < 0; !out.Hidden {
		out.Is = m.Variables[p.Value].Name
	}
	for r := p.In; r != nil; r = r.In {
		out.Base64 = append(out.Base64, packed{[2]int{r.Start, r.End}, r.URL, r.Bare, r.Width, r.Break, escapesOf(r.Escapes)})
	}
	return out
}

func escapesOf(list []replace.Escape) []escape {
	var out []escape
	for _, e := range list {
		out = append(out, escape{codes[e.Code], e.Signs, e.Lower})
	}
	return out
}

// Read reads a map whole. It refuses one that is cut off, or holds a line that Write makes none of.
func Read(r io.Reader) (*Map, error) {
	s := bufio.NewScanner(io.LimitReader(r, maxMap))
	s.Buffer(nil, maxLine)
	line := func(v any) bool {
		return s.Scan() && json.Unmarshal(s.Bytes(), v, json.RejectUnknownMembers(true)) == nil
	}
	var h header
	if !s.Scan() || json.Unmarshal(s.Bytes(), &h) != nil || h.Map < 1 {
		return nil, ErrMap
	}
	if h.Map > Version {
		return nil, ErrVersion
	}
	if h.Variables < 0 || h.Places < 0 {
		return nil, ErrMap
	}
	m := &Map{}
	index := map[string]int{}
	for i := range h.Variables {
		var v Variable
		if !line(&v) || !validName.MatchString(v.Name) || !v.Kind.known() || v.Value == "" {
			return nil, ErrMap
		}
		if _, twice := index[v.Name]; twice {
			return nil, ErrMap
		}
		index[v.Name] = i
		m.Variables = append(m.Variables, v)
	}
	for _, v := range m.Variables {
		if _, ok := index[v.From]; v.From != "" && !ok {
			return nil, ErrMap
		}
	}
	files := map[string]int{}
	for range h.Places {
		var p place
		if !line(&p) || p.In == "" || p.At[0] < 0 || p.At[1] < p.At[0] {
			return nil, ErrMap
		}
		n, ok := files[p.In]
		if !ok {
			n = len(m.Files)
			files[p.In] = n
			m.Files = append(m.Files, File{Name: p.In})
		}
		f := &m.Files[n]
		if p.Cert > 0 {
			f.Certs = append(f.Certs, Cert{p.At[0], p.At[1], p.Cert, p.Break})
			continue
		}
		found, ok := p.found(index)
		if !ok {
			return nil, ErrMap
		}
		f.Places = append(f.Places, found)
	}
	if s.Scan() || s.Err() != nil {
		return nil, ErrMap
	}
	return m, nil
}

func (p place) found(index map[string]int) (replace.Found, bool) {
	f := replace.Found{Start: p.At[0], End: p.At[1], Value: -1}
	if !p.Hidden {
		v, ok := index[p.Is]
		if !ok {
			return f, false
		}
		f.Value = v
	}
	c, d := slices.Index(cases, p.Case), slices.Index(deriving, p.Derived)
	escapes, ok := unescapes(p.Escapes)
	if c < 0 || d < 0 || !ok {
		return f, false
	}
	f.Form = replace.Form{Notation: p.Notation, Case: replace.Case(c), Derived: replace.Derived(d), //nolint:gosec // few
		Escapes: escapes}
	at := &f.In
	for _, r := range p.Base64 {
		escapes, ok := unescapes(r.Escapes)
		if !ok || r.At[0] < 0 || r.At[1] < r.At[0] || r.Width < 0 {
			return f, false
		}
		*at = &replace.Run{Start: r.At[0], End: r.At[1], URL: r.URL, Bare: r.Bare, Width: r.Width, Break: r.Break,
			Escapes: escapes}
		at = &(*at).In
	}
	return f, true
}

func unescapes(list []escape) ([]replace.Escape, bool) {
	var out []replace.Escape
	for _, e := range list {
		c := slices.Index(codes, e.For)
		if c < 1 {
			return nil, false
		}
		out = append(out, replace.Escape{Code: replace.Code(c), Signs: e.Signs, Lower: e.Lower}) //nolint:gosec // few
	}
	return out, true
}
