// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"regexp"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/internal/rules"
)

// decodeStrict reads one JSON object holding only v's fields, named exactly, each once.
func decodeStrict(line []byte, v any) error {
	if json.Unmarshal(line, v, json.RejectUnknownMembers(true)) != nil {
		return errList
	}
	return nil
}

// jsonDecoder reads a body the one way every reader of a body here does.
func jsonDecoder(body []byte) *jsontext.Decoder {
	return jsontext.NewDecoder(bytes.NewReader(body), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
}

const bom = "\xef\xbb\xbf"

// cutBOM is body without one leading UTF-8 byte-order mark, which RFC 8259 lets a reader ignore, and whether it had one.
func cutBOM(body []byte) ([]byte, bool) {
	rest, ok := bytes.CutPrefix(body, []byte(bom))
	return rest, ok
}

// maxDepth is the deepest a body nests and is read as JSON, as the capture's crawl reads one, which keeps every
// pointer short.
const maxDepth = 64

// validJSON says whether body is one JSON value, nested at most maxDepth deep, as the rules and the sweep read
// one.
func validJSON(body []byte) bool { return depthOf(body) >= 0 }

// depthOf is how deep the brackets of body nest when it is one JSON value as validJSON reads one, else -1.
func depthOf(body []byte) int {
	d := jsonDecoder(body)
	most := 0
	for {
		if _, err := d.ReadToken(); err != nil || d.StackDepth() > maxDepth {
			return -1
		}
		if most = max(most, d.StackDepth()); d.StackDepth() == 0 {
			break
		}
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return -1
	}
	return most
}

// eachJSONString calls each of fs with each string of a JSON text, member names included, and with each number, in
// order, as far as it reads as JSON. The path they are given is reused after they return.
func eachJSONString(body []byte, fs ...func(rules.Leaf) error) error {
	_, err := (*rules.Set)(nil).Scan(body, false, nil, func(l rules.Leaf) error {
		for _, f := range fs {
			if err := f(l); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// pointerOf is the JSON pointer of path.
func pointerOf(path []string) string {
	return jsondoc.Pointer(path...)
}

func appendQuoted(dst []byte, s string) []byte {
	const hex = "0123456789abcdef"
	dst = append(dst, '"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			dst = append(dst, '\\', c)
		case c < 0x20:
			dst = append(dst, '\\', 'u', '0', '0', hex[c>>4], hex[c&15])
		default:
			dst = append(dst, c)
		}
	}
	return append(dst, '"')
}

// rewriteStrings passes each string value and each number of a JSON text through rewrite, re-encoding only a string
// whose value changed, so no other byte moves, and returns the number changed. A number rewrite gives a number.
// rewrite is given which segments of the path are array indexes, and the offset of the value; a member name that names
// gives back changed is rewritten too. It reports to hit, in the one pass, what set classes, each hit before the
// string it is at is rewritten.
func rewriteStrings(body []byte, set *rules.Set, hit func(rules.Hit),
	rewrite func(v string, path []string, index []bool, at int, number bool) string,
	names func(v string, path []string, index []bool) string) ([]byte, int, error) {
	var out []byte
	last, changed := 0, 0
	_, err := set.Scan(body, false, hit, func(s rules.Leaf) error {
		v := string(body[s.Start:s.End])
		if !s.Number {
			v = rules.Unquote(body[s.Start:s.End])
		}
		r := v
		switch {
		case s.Name && names != nil:
			r = names(v, s.Names, s.Index)
		case !s.Name:
			r = rewrite(v, s.Names, s.Index, s.Start, s.Number)
		}
		if r == v {
			return nil
		}
		if out == nil {
			out = make([]byte, 0, len(body)+len(body)/8)
		}
		out = append(out, body[last:s.Start]...)
		if s.Number {
			out = append(out, r...)
		} else {
			out = appendQuoted(out, r)
		}
		last = s.End
		changed++
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	if out == nil {
		return body, 0, nil
	}
	return append(out, body[last:]...), changed, nil
}

// embeddedJSON is the document a string holds, if it is one: an object or an array, any white space before it.
func embeddedJSON(v string) ([]byte, bool) {
	if !startsJSON(v) {
		return nil, false
	}
	b := []byte(v)
	if n := depthOf(b); n >= 0 && n <= maxNesting {
		return b, true
	}
	return nil, false
}

// maxNesting is how deep an embedded document's brackets nest and it is still read.
const maxNesting = 3

var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?`)

// startsJSON says whether a string starts as JSON: a bracket, then the start of a value or the closing bracket.
// An object's value starts with a name. A bracket that one number or literal closes, or that closes at once, is
// JSON only with nothing after it, so a bracketed number or date that starts a line of text is no JSON.
func startsJSON(v string) bool {
	t := strings.TrimLeft(v, blanks)
	if t == "" || t[0] != '{' && t[0] != '[' {
		return false
	}
	open := t[0]
	t = strings.TrimLeft(t[1:], blanks)
	if t == "" {
		return false
	}
	alone := func(rest string) bool {
		rest = strings.TrimLeft(rest, blanks)
		switch {
		case rest == "" || open == '[' && rest[0] == ',':
			return true
		case open == '[' && rest[0] == ']' || open == '{' && rest[0] == '}':
			return strings.TrimLeft(rest[1:], blanks) == ""
		}
		return false
	}
	switch {
	case t[0] == '"' || open == '[' && (t[0] == '{' || t[0] == '['):
		return true
	case t[0] == ']' || t[0] == '}':
		return alone(t)
	case open == '{':
		return false
	}
	if n := jsonNumber.FindString(t); n != "" {
		return alone(t[len(n):])
	}
	for _, w := range []string{"true", "false", "null"} {
		if rest, ok := strings.CutPrefix(t, w); ok {
			return alone(rest)
		}
	}
	return false
}

// maxEmbedded is how many documents deep the strings of a body are read as JSON.
const maxEmbedded = 2
