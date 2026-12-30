// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/json/jsontext"
	"mime"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/credential"
)

// maxPieces is the most pieces a sidecar is read in: what stands past them is not read.
const maxPieces = 1 << 14

// piece is one stretch of a trace's body: a JSON document, text, or what cannot be read.
type piece struct {
	start, end int
	doc        []byte // the document as JSON, nil for none
	sep        string // what an event's lines are joined by in the body, a line's end in doc
	closing    int    // the bytes at doc's end that close what the body left open
	lost       bool
}

// write is doc, swept, as the body holds it.
func (p piece) write(doc []byte) []byte {
	doc = doc[:len(doc)-p.closing]
	if p.sep != "" {
		doc = bytes.ReplaceAll(doc, []byte("\n"), []byte(p.sep))
	}
	return doc
}

// pieceKey is where the collector keeps what it learns of the nth document of the sidecar at place i: no body's place.
func pieceKey(i, n int) int { return -(2*i*maxPieces + n) - 1 }

// piecesOf splits a body of the media type typ, in order and leaving out nothing, into what is read each its own way.
// A body that is JSON is one document. One that starts as JSON is the documents in a row that it starts with, the last
// as far as its members are whole, and the rest is lost. An event stream is its events' data, each read so. Any other
// text is text, but for the documents that stand whole in it; and what is no text, though its type says it is one or it
// is packed, is lost.
func piecesOf(typ string, data []byte) []piece {
	if validJSON(data) {
		return []piece{{end: len(data), doc: data}}
	}
	s := splitter{data: data}
	switch lines := dataLine.FindAllSubmatchIndex(data, -1); {
	case startsJSON(string(data)):
		s.documents(0, len(data), "")
	case lines != nil:
		s.events(lines)
	case unreadable(typ, data):
		return []piece{{end: len(data), lost: true}}
	default:
		s.within(0, len(data))
	}
	s.text(len(data))
	return s.out
}

// packed are the first bytes of the common archives and compressed forms.
var packed = []string{"\x1f\x8b", "\x28\xb5\x2f\xfd", "\xfd7zXZ\x00", "BZh", "PK\x03\x04", "\x78\x01", "\x78\x9c", "\x78\xda"}

// unreadable says whether a body is not text and yet is said to be, or is packed, so that sweeping its bytes would say
// nothing of what it holds.
func unreadable(typ string, data []byte) bool {
	control := func(r rune) bool { return r < ' ' && r != '\t' && r != '\r' && r != '\n' }
	if bytes.IndexByte(data, 0) < 0 && (utf8.Valid(data) || bytes.IndexFunc(data, control) < 0) {
		return false // text, in an encoding of one byte at least
	}
	if slices.ContainsFunc(packed, func(p string) bool { return bytes.HasPrefix(data, []byte(p)) }) {
		return true
	}
	media, _, _ := mime.ParseMediaType(typ)
	kind, sub, _ := strings.Cut(media, "/")
	return media == "" || kind == "text" || strings.HasSuffix(sub, "json") || strings.HasSuffix(sub, "xml") ||
		sub == "x-www-form-urlencoded"
}

type splitter struct {
	data []byte
	at   int // how far out reaches
	out  []piece
}

// text takes the bytes up to end as text.
func (s *splitter) text(end int) {
	if end > s.at {
		s.out = append(s.out, piece{start: s.at, end: end, lost: len(s.out) >= maxPieces})
		s.at = end
	}
}

func (s *splitter) add(p piece) {
	if len(s.out) >= maxPieces {
		return // left to the last text, which is lost
	}
	s.text(p.start)
	s.out = append(s.out, p)
	s.at = p.end
}

// documents reads the documents that data[from:to] starts with, whose lines stand sep apart, and loses the rest.
func (s *splitter) documents(from, to int, sep string) {
	in := s.data[from:to]
	if sep != "" {
		joined := bytes.ReplaceAll(in, []byte(sep), []byte("\n"))
		n, closing := wholeJSON(joined)
		// The end in the body is the end in the document and what its lines were joined by before it.
		end := from + n + bytes.Count(joined[:n], []byte("\n"))*(len(sep)-1)
		s.document(piece{start: from, end: end, doc: slices.Concat(joined[:n], closing), sep: sep, closing: len(closing)}, to)
		return
	}
	for from < to && startsJSON(string(s.data[from:min(to, from+startBytes)])) {
		n, closing := wholeJSON(s.data[from:to])
		s.document(piece{start: from, end: from + n, doc: slices.Concat(s.data[from:from+n], closing), closing: len(closing)}, 0)
		if from += n; len(closing) > 0 || n == 0 {
			break
		}
		for from < to && strings.IndexByte(blanks, s.data[from]) >= 0 {
			from++
		}
	}
	s.lose(from, to)
}

// startBytes are as many of a document's first bytes as tell that it starts one.
const startBytes = 64

func (s *splitter) document(p piece, to int) {
	if p.end > p.start {
		s.add(p)
	}
	s.lose(p.end, to)
}

// lose takes data[from:to] as what cannot be read, unless it is a redaction already or blank.
func (s *splitter) lose(from, to int) {
	if from < to && !credential.Marked(string(s.data[from:to])) && len(bytes.TrimSpace(s.data[from:to])) > 0 {
		s.add(piece{start: from, end: to, lost: true})
	}
}

// dataLine is a line of an event's data, less its end.
var dataLine = regexp.MustCompile(`(?m)^(data:[ \t]?)([^\r\n]*)`)

// events reads the data of each event, one or more data lines in a row.
func (s *splitter) events(lines [][]int) {
	for k := 0; k < len(lines); {
		from, to, sep, even := lines[k][4], lines[k][5], "", true
		first := string(s.data[from:to])
		for k++; k < len(lines); k++ {
			gap := string(s.data[to:lines[k][4]])
			if end := string(s.data[to:lines[k][0]]); end != "\n" && end != "\r\n" {
				break
			}
			if sep == "" {
				sep = gap
			}
			even, to = even && gap == sep, lines[k][5]
		}
		switch {
		case strings.TrimSpace(first) == "{" || strings.TrimSpace(first) == "[" || startsJSON(first):
			if even {
				s.documents(from, to, sep)
			} else {
				s.lose(from, to)
			}
		default:
			s.within(from, to)
		}
	}
}

// maxTries bounds the brackets in one text that turn out to start no document, each of which may cost a read of the rest.
const maxTries = 64

// opening is where a document may start in text: an object, or an array of them.
var opening = regexp.MustCompile(`[{]\s*"|\[\s*[{]\s*"`)

// within reads the documents that stand whole in the text data[from:to].
func (s *splitter) within(from, to int) {
	for tries := 0; tries < maxTries; {
		m := opening.FindIndex(s.data[from:to])
		if m == nil {
			return
		}
		from += m[0]
		n, closing := wholeJSON(s.data[from:to])
		if len(closing) > 0 || n == 0 {
			tries++
			from++
			continue
		}
		s.add(piece{start: from, end: from + n, doc: s.data[from : from+n]})
		from += n
	}
}

// leading is the JSON document that a body is, or that it starts with as far as its members are whole; nil for none.
func leading(data []byte) []byte {
	if validJSON(data) {
		return data
	}
	if n, closing := wholeJSON(data); startsJSON(string(data[:min(len(data), startBytes)])) && n > 0 {
		return slices.Concat(data[:n], closing)
	}
	return nil
}

// wholeJSON is how far data reads as one JSON value of whole members, and what closes it there: nothing for a value that
// is whole. A number that data ends in may go on, so it is not whole.
func wholeJSON(data []byte) (n int, closing []byte) {
	d := jsonDecoder(data)
	for {
		tok, err := d.ReadToken()
		if err != nil || d.StackDepth() > maxDepth {
			return n, closing
		}
		at := int(d.InputOffset())
		if at == len(data) && tok.Kind() == '0' {
			return n, closing
		}
		depth := d.StackDepth()
		if depth == 0 {
			return at, nil
		}
		if kind, length := d.StackIndex(depth); kind == '{' && length%2 == 1 {
			continue // a name with no value yet
		}
		n, closing = at, closing[:0]
		for i := depth; i > 0; i-- {
			if kind, _ := d.StackIndex(i); kind == jsontext.KindBeginObject {
				closing = append(closing, '}')
			} else {
				closing = append(closing, ']')
			}
		}
	}
}
