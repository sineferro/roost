// SPDX-License-Identifier: BSD-3-Clause

package rules

import (
	"bytes"
	"encoding/json/jsontext"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/sineferro/roost/identity"
)

// Unquote is the value of a JSON string, quotes included, read the one way every reader of a value reads it:
// escapes decoded, an escaped lone surrogate as U+FFFD, and bytes that are not UTF-8 kept as they are.
func Unquote(raw []byte) string {
	if len(raw) < 2 {
		return ""
	}
	in := raw[1 : len(raw)-1]
	if bytes.IndexByte(in, '\\') < 0 {
		return string(in)
	}
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		if in[i] != '\\' || i+1 == len(in) {
			out = append(out, in[i])
			continue
		}
		i++
		switch c := in[i]; c {
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			r, ok := hex4(in[i+1:])
			if !ok {
				out = append(out, '\\', c)
				continue
			}
			i += 4
			if utf16.IsSurrogate(r) {
				r2, ok := rune(0), false
				if i+2 < len(in) && in[i+1] == '\\' && in[i+2] == 'u' {
					r2, ok = hex4(in[i+3:])
				}
				if d := utf16.DecodeRune(r, r2); ok && d != utf8.RuneError {
					r, i = d, i+6
				} else {
					r = utf8.RuneError
				}
			}
			out = utf8.AppendRune(out, r)
		default:
			out = append(out, c)
		}
	}
	return string(out)
}

func hex4(b []byte) (rune, bool) {
	if len(b) < 4 {
		return 0, false
	}
	v, err := strconv.ParseUint(string(b[:4]), 16, 16)
	return rune(v), err == nil
}

// TypeOf is the last part of the resource's @odata.type, after its version.
func TypeOf(body []byte) (string, error) {
	d := jsontext.NewDecoder(bytes.NewReader(body), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	tok, err := d.ReadToken()
	if err != nil {
		return "", err
	}
	if tok.Kind() != '{' {
		return "", nil
	}
	typ := ""
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return "", err
		}
		if name.String() == "@odata.type" && d.PeekKind() == '"' {
			v, err := d.ReadToken()
			if err != nil {
				return "", err
			}
			if typ == "" {
				typ = strings.TrimPrefix(v.String(), "#")
				typ = typ[strings.LastIndexByte(typ, '.')+1:]
			}
			continue
		}
		if err := d.SkipValue(); err != nil {
			return "", err
		}
	}
	return typ, nil
}

// minGuessed is the fewest digits of a number that only its member's name says is an identifier and that is swept for: a
// shorter one is as well a speed or a size of another member.
const minGuessed = 7

type walker struct {
	s     *Set
	typ   string
	d     *jsontext.Decoder
	f     func(Hit)
	leaf  func(Leaf) error
	names []string
	index []bool
	plain bool
	// pend is the string or number just read, held until the hits of its member are reported.
	pend     Leaf
	pending  bool
	leafFail error
	last     []byte // the string last read, quotes included
	body     []byte
	object   int // where the object being read begins
	// products are the part numbers and the models of that object, nil until a SKU of it asks.
	products map[string]bool
}

// Leaf is a member name, string or number of a body, with the path to it: the member names and array indexes as
// written, a name's own among them, and which segments are indexes. The paths are valid only while the callback runs.
type Leaf struct {
	Start, End   int // the span in the body, quotes included
	Name, Number bool
	// Ruled says a string or number is under a rule of any action, its member's own or one it inherits.
	Ruled bool
	// Kept says that the rule keeps it.
	Kept  bool
	Names []string
	Index []bool
}

// Walk reports to f each classed value and each kept or review property of the body, in document order, and
// returns the body's resource type. A rule on a member holding an object or array classes every string inside
// it, but for annotations and members a rule of their own names.
func (s *Set) Walk(body []byte, f func(Hit)) (string, error) { return s.Scan(body, false, f, nil) }

// Scan is Walk, which with all reports as well each string no rule classes as an identifier that a member holds alone,
// and calls leaf, if given, with each member name, string and number, in order, a string or number after the hits of its
// member. A set reads one JSON value and refuses what follows it, and refuses a body whose root object is cut short
// before any leaf, as its type is read first. A nil set holds no rule and gives no type; it reads every value of the
// body, and as far as it reads as JSON, so a cut gives its leaves up to it.
func (s *Set) Scan(body []byte, all bool, f func(Hit), leaf func(Leaf) error) (string, error) {
	typ := ""
	if s != nil {
		var err error
		if typ, err = TypeOf(body); err != nil {
			return "", errRefused
		}
	}
	return s.ScanAs(body, typ, all, f, leaf)
}

// ScanAs is Scan for a body whose type the caller has read.
func (s *Set) ScanAs(body []byte, typ string, plain bool, f func(Hit), leaf func(Leaf) error) (string, error) {
	if f == nil {
		f = func(Hit) {}
	}
	w := &walker{s: s, typ: typ, f: f, plain: plain, leaf: leaf, body: body,
		d: jsontext.NewDecoder(bytes.NewReader(body), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))}
	err := w.run()
	if w.leafFail != nil {
		return "", w.leafFail
	}
	if err != nil {
		return "", errRefused
	}
	return typ, nil
}

func (w *walker) run() error {
	for w.d.PeekKind() != 0 {
		if _, err := w.value(nil, false); err != nil {
			return err
		}
		if err := w.flush(); err != nil {
			return err
		}
		if w.s != nil {
			break
		}
	}
	if _, err := w.d.ReadToken(); err != io.EOF {
		return errRefused
	}
	return nil
}

// flush reports the string or number last read, if it is not yet.
func (w *walker) flush() error {
	if !w.pending {
		return nil
	}
	w.pending = false
	if w.leaf == nil {
		return nil
	}
	w.pend.Names, w.pend.Index = w.names, w.index
	if err := w.leaf(w.pend); err != nil {
		w.leafFail = err
		return err
	}
	return nil
}

// value reads one value under rule r, nil for none; direct says it is the value of r's own member. It returns
// the offset of a string read, or -1.
func (w *walker) value(r *entry, direct bool) (int, error) {
	switch w.d.PeekKind() {
	case '{':
		if _, err := w.d.ReadToken(); err != nil {
			return -1, err
		}
		if r != nil && r.kind.guess != Ruled {
			r = nil // what a name's words say is of its own value
		}
		outer, products := w.object, w.products
		w.object, w.products = int(w.d.InputOffset())-1, nil
		defer func() { w.object, w.products = outer, products }()
		for w.d.PeekKind() != '}' {
			raw, err := w.d.ReadValue()
			if err != nil {
				return -1, err
			}
			name := Unquote(raw)
			w.names, w.index = append(w.names, name), append(w.index, false)
			if w.leaf != nil {
				end := int(w.d.InputOffset())
				if err := w.leaf(Leaf{Start: end - len(raw), End: end, Name: true, Names: w.names, Index: w.index}); err != nil {
					w.leafFail = err
					return -1, err
				}
			}
			next, own := r, false
			if strings.HasPrefix(name, "@") {
				next = nil
			}
			var e *entry
			if w.s != nil {
				if e = w.s.match(name, w.typ); e == nil && r == nil {
					e = worded(w.names...)
				}
			}
			// A rule of another file takes over from the one it inherits only to tighten it, or to give an earlier
			// file's class.
			ok := e != nil && (r == nil || r.file == e.file || e.identifier() && (!r.identifier() || e.file < r.file))
			switch {
			case r != nil && r.whole && (!ok || e.Class != string(identity.Secret)):
				// What a key store's subject or issuer holds is listed with it, whatever rules its members have.
			case ok && e.Members != nil:
				// A rule on some members keeps no value of its own, and reads only the resource's own member.
				next = nil
				if len(w.names) == 1 && name == e.name {
					next = e
				}
			case ok:
				next, own = e, true
			case r != nil && r.Members != nil:
				if own = len(w.names) == 2 && slices.Contains(r.Members, name) && w.d.PeekKind() == '"'; !own {
					next = nil
				}
			}
			at, err := w.value(next, own)
			if err != nil {
				return -1, err
			}
			if own {
				switch next.Action {
				case ActionKeep:
					if at >= 0 {
						w.f(Hit{Kind: Keep, Offset: at, Value: Unquote(w.last)})
					}
				case ActionReview:
					w.f(Hit{Kind: Review, Offset: at, Names: slices.Clone(w.names),
						Index: slices.Clone(w.index)})
				}
			}
			if err := w.flush(); err != nil {
				return -1, err
			}
			w.names, w.index = w.names[:len(w.names)-1], w.index[:len(w.index)-1]
		}
		_, err := w.d.ReadToken()
		return -1, err
	case '[':
		if _, err := w.d.ReadToken(); err != nil {
			return -1, err
		}
		for i := 0; w.d.PeekKind() != ']'; i++ {
			if w.d.PeekKind() == 0 {
				return -1, io.ErrUnexpectedEOF
			}
			w.names, w.index = append(w.names, strconv.Itoa(i)), append(w.index, true)
			if _, err := w.value(r, false); err != nil {
				return -1, err
			}
			if err := w.flush(); err != nil {
				return -1, err
			}
			w.names, w.index = w.names[:len(w.names)-1], w.index[:len(w.index)-1]
		}
		_, err := w.d.ReadToken()
		return -1, err
	case '"':
		raw, err := w.d.ReadValue()
		if err != nil {
			return -1, err
		}
		at := int(w.d.InputOffset()) - len(raw)
		if r != nil && r.leaves(Unquote(raw), false) {
			r = nil
		}
		w.last = raw
		w.pend, w.pending = Leaf{Start: at, End: at + len(raw), Ruled: r != nil,
			Kept: r != nil && r.Action == ActionKeep}, true
		if r == nil || !r.identifier() {
			if w.plain && direct && r != nil && r.Action == ActionVocabulary {
				w.f(Hit{Kind: Plain, Value: Unquote(raw), Offset: at})
			}
			return at, nil
		}
		v := Unquote(raw)
		h, ok := w.s.identify(r, v)
		if !ok {
			return at, nil
		}
		if h.Short && len(v) == 2 && strings.HasSuffix(w.names[len(w.names)-1], "Country") {
			w.f(Hit{Kind: Review, Offset: at, Names: slices.Clone(w.names), Index: slices.Clone(w.index)})
			return at, nil
		}
		h.Offset, h.Names = at, w.names
		if h.SKU = direct && r.name == "SKU"; h.SKU && w.product(v) {
			h.Kind, h.Value, w.pend.Kept = Keep, v, true
		}
		w.f(h)
		if h.Original.Class != identity.Name || h.Short || !strings.Contains(v, "://") {
			return at, nil
		}
		if o, _, ok := w.s.classify(Rule{Class: string(identity.Name)}, Host(v)); ok {
			w.f(Hit{Kind: Identify, Original: o, Offset: -1, Names: w.names, Rule: h.Rule, Guess: h.Guess})
		}
		return at, nil
	case '0':
		raw, err := w.d.ReadValue()
		if err != nil {
			return -1, err
		}
		end := int(w.d.InputOffset())
		if r != nil && r.leaves(string(raw), true) {
			r = nil
		}
		w.pend, w.pending = Leaf{Start: end - len(raw), End: end, Number: true, Ruled: r != nil}, true
		// A number keeps its type, so whatever the rule's class it is drawn as a serial of digits; under a timestamp
		// rule it is an epoch, which only a shift moves.
		o := identity.Original{Class: identity.Serial, Value: string(raw), Number: true}
		if r != nil && r.Class == string(identity.Timestamp) {
			o.Class = identity.Timestamp
		}
		switch {
		case r == nil || !r.identifier():
		case o.Class == identity.Timestamp ||
			!w.s.Skip(identity.Serial, o.Value) && (r.kind.guess == Ruled || len(o.Value) >= minGuessed):
			w.f(Hit{Kind: Identify, Original: o, Offset: -1, Names: w.names, Rule: w.s.origin(r), Guess: r.kind.guess})
		case r.Class == string(identity.IP) || strings.Trim(o.Value, "-0.") == "":
			// An address written as a small number is one of a bus.
		default:
			w.f(Hit{Kind: Rough, Offset: end - len(raw)})
		}
		return -1, nil
	case 0:
		_, err := w.d.ReadToken()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return -1, err
	}
	_, err := w.d.ReadToken()
	return -1, err
}

// product says whether v, a SKU of the object being read, is the text of its part number or its model too, blanks at the ends
// aside: some makers write a unit's tag there, and others what the product is sold as.
func (w *walker) product(v string) bool {
	if w.products == nil {
		w.products = productsOf(w.body[w.object:])
	}
	return w.products[strings.TrimSpace(v)]
}

// productsOf are the part numbers and the models of the object that body starts with, without the blanks at their ends.
func productsOf(body []byte) map[string]bool {
	out := map[string]bool{}
	d := jsontext.NewDecoder(bytes.NewReader(body), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	_, err := d.ReadToken()
	for err == nil && d.PeekKind() != '}' {
		var name, value jsontext.Value
		if name, err = d.ReadValue(); err != nil {
			break
		}
		if n := Unquote(name); n != "PartNumber" && n != "Model" || d.PeekKind() != '"' {
			err = d.SkipValue()
		} else if value, err = d.ReadValue(); err == nil {
			out[strings.TrimSpace(Unquote(value))] = true
		}
	}
	return out
}

func isName(v string) bool {
	if v == "" || len(v) > 253 {
		return false
	}
	labels := strings.Split(v, ".")
	for _, l := range labels {
		if l == "" || strings.Trim(l, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
			return false
		}
	}
	last := labels[len(labels)-1]
	return strings.ContainsAny(last, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
}
