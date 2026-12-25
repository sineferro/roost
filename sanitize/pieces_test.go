// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"strings"
	"testing"
)

// shownPieces is a body's pieces: text as it is, a document in guillemets of its own with what closes it, a lost stretch
// by its length.
func shownPieces(typ, body string) string {
	var out []string
	for _, p := range piecesOf(typ, []byte(body)) {
		switch {
		case p.lost:
			out = append(out, "lost "+body[p.start:p.end])
		case p.doc != nil:
			out = append(out, "doc "+string(p.doc))
		default:
			out = append(out, "text "+body[p.start:p.end])
		}
	}
	return strings.Join(out, "|")
}

// A trace's body is read as the documents it holds, as far as their members are whole, and as text; what is neither is
// lost.
func TestPieces(t *testing.T) {
	for name, c := range map[string]struct{ typ, body, want string }{
		"one document":              {body: `{"a": 1}`, want: `doc {"a": 1}`},
		"cut in a string":           {body: `{"a": {"b": "x", "c": "y`, want: `doc {"a": {"b": "x"}}|lost , "c": "y`},
		"cut in a number":           {body: `{"a": "x", "b": 12`, want: `doc {"a": "x"}|lost , "b": 12`},
		"cut after a number":        {body: `[1, 12,`, want: `doc [1, 12]|lost ,`},
		"cut before any member":     {body: `{"a": "x`, want: `doc {}|lost "a": "x`},
		"cut, and redacted already": {body: `{"a": "x"<redacted:9>`, want: `doc {"a": "x"}|text <redacted:9>`},
		"bytes after":               {body: `{"a": 1} x`, want: `doc {"a": 1}|text  |lost x`},
		"documents in a row":        {body: "{\"a\": 1}\n[2, 3]\n", want: "doc {\"a\": 1}|text \n|doc [2, 3]|text \n"},
		"events": {body: "id: 1\ndata: {\"a\": 1}\n\ndata: up\n",
			want: "text id: 1\ndata: |doc {\"a\": 1}|text \n\ndata: up\n"},
		"an event of lines":            {body: "data: {\ndata: \"a\": 1}\n\n", want: "text data: |doc {\n\"a\": 1}|text \n\n"},
		"an event cut short":           {body: `data: {"a": 1, "b`, want: `text data: |doc {"a": 1}|lost , "b`},
		"a document in text":           {body: `got {"a": 1} back`, want: `text got |doc {"a": 1}|text  back`},
		"braces in text":               {body: `set {a, b} [2]`, want: `text set {a, b} [2]`},
		"text of one byte a character": {typ: "text/plain", body: "caf\xe9", want: "text caf\xe9"},
		"bytes said to be text":        {typ: "application/json", body: "\x03\xff\x00", want: "lost \x03\xff\x00"},
		"bytes of an image":            {typ: "image/png", body: "\x03\xff\x00", want: "text \x03\xff\x00"},
		"packed bytes": {typ: "application/octet-stream", body: "\x1f\x8b\x08\x00",
			want: "lost \x1f\x8b\x08\x00"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := shownPieces(c.typ, c.body); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
	t.Run("past the bound, the rest is lost", func(t *testing.T) {
		ps := piecesOf("", []byte(strings.Repeat("{\"a\": 1}\n", maxPieces)))
		if last := ps[len(ps)-1]; len(ps) > maxPieces+2 || !last.lost {
			t.Errorf("%d pieces, the last lost %v", len(ps), last.lost)
		}
	})
}

// The pieces of a body are the whole of it, in order, and a document written back unswept is what the body held.
func FuzzPieces(f *testing.F) {
	for _, s := range []string{`{"a": {"b": "x", "c": "y`, "{\"a\": 1}\n[2]", "data: {\ndata: \"a\": 1}\n\ndata: x",
		"data: {\r\ndata: \"a\": 1}",
		`x {"a": 1} y`, `[1, 12`, `{"a": "x"<redacted:9>`, "data:{\ndata: \"a\":1}", "\x03\xff\x00"} {
		f.Add("", []byte(s))
	}
	f.Fuzz(func(t *testing.T, typ string, data []byte) {
		at := 0
		for _, p := range piecesOf(typ, data) {
			if p.start != at || p.end <= p.start && len(data) > 0 {
				t.Fatalf("a piece at [%d, %d) after %d", p.start, p.end, at)
			}
			at = p.end
			if p.doc != nil && (!validJSON(p.doc) || !bytes.Equal(p.write(p.doc), data[p.start:p.end])) {
				t.Fatalf("the document %q of %q", p.doc, data[p.start:p.end])
			}
		}
		if at != len(data) {
			t.Fatalf("%d of %d bytes", at, len(data))
		}
	})
}
