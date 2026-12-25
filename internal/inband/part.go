// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"bytes"
	"errors"
	"regexp"
	"strings"

	"github.com/sineferro/roost/identity"
)

// Tool is a tool whose output is read, by the name its file has.
type Tool string

// The tools. LSPCI and LSPCIVerbose are read alike, and are two so that a machine's directory can hold both.
const (
	LSPCI        Tool = "lspci"
	LSPCIVerbose Tool = "lspci-vvv"
	LSHW         Tool = "lshw.json"
	DMIDecode    Tool = "dmidecode"
	SysDevices   Tool = "sys-devices"
)

// Tools are the tools, in the order they are read.
var Tools = []Tool{LSPCI, LSPCIVerbose, LSHW, DMIDecode, SysDevices}

var readers = map[Tool]func([]byte) ([]part, error){LSPCI: readLSPCI, LSPCIVerbose: readLSPCI, LSHW: readLSHW,
	DMIDecode: readDMI, SysDevices: readSys}

// ErrForm refuses a file that is not in its tool's form, and ErrEmpty one that holds nothing.
var (
	ErrForm  = errors.New("is not in its tool's form")
	ErrEmpty = errors.New("is empty")
)

// kind is what is done with a part. The zero kind is unread, so what a reader forgets is redacted.
type kind int

const (
	unread     kind = iota // not known: redacted, and told of
	fixed                  // from a closed vocabulary or a strict form: kept, and never swept
	text                   // kept, but for the originals and shapes in it
	version                // text in which four numbers with dots, or a long number, are a version
	partNumber             // text in which a run of hexadecimal digits inside a longer word is the word's
	public                 // text from the public list of PCI ids, in which a name with dots is a company's
	field                  // an identifier: replaced whole, but for a placeholder
	unsure                 // may hold an identifier: redacted, unless it is an original
	drop                   // of no use, as an address in memory: redacted, and not told of
)

// isText says whether what is done is to keep the text, but for what is found in it.
func (k kind) isText() bool { return k == text || k == version || k == partNumber || k == public }

// anyShape is the class of a field that holds an identifier of one shape or another.
const anyShape identity.Class = ""

// rule is what is done with the value of a field, and the class of a kind field.
type rule struct {
	kind  kind
	class identity.Class
}

// part is a span of a file. A quoted one is a JSON string or number with its quotes. Place says what it is, in words of this
// package alone.
type part struct {
	at, end int
	rule
	quoted bool
	place  string
}

// pieceSize is about how much of a listing, whose lines stand alone, is taken apart at once: its parts take far more
// memory than it does.
const pieceSize = 1 << 20

// split calls f with each part of data as its tool's reader takes it apart: every byte, in order. A file of which nothing
// is read is refused, at the end, so what f made of one is to be thrown away.
func split(tool Tool, data []byte, f func(part)) error {
	read, ok := readers[tool]
	if !ok || bytes.IndexByte(data, 0) >= 0 {
		return ErrForm
	}
	if len(data) == 0 {
		return ErrEmpty
	}
	some := false
	for at := 0; at < len(data); {
		end := len(data)
		if tool == SysDevices && end-at > pieceSize {
			if i := bytes.IndexByte(data[at+pieceSize:], '\n'); i >= 0 {
				end = at + pieceSize + i + 1
			}
		}
		parts, err := read(data[at:end])
		if err != nil {
			return err
		}
		for _, p := range parts {
			some = some || p.kind != unread && p.place != "" || strings.Contains(valueOf(p, data[at:end]), "<redacted:")
			p.at, p.end = p.at+at, p.end+at
			f(p)
		}
		at = end
	}
	if !some {
		return ErrForm
	}
	return nil
}

// cutter makes the parts of a file one after the other.
type cutter struct {
	data  []byte
	at    int
	parts []part
}

// to ends a part at end.
func (c *cutter) to(end int, r rule, place string) {
	if end > c.at {
		c.parts = append(c.parts, part{at: c.at, end: end, rule: r, place: place})
		c.at = end
	}
}

// keep ends a part that is kept as it is.
func (c *cutter) keep(end int) { c.to(end, rule{kind: fixed}, "") }

// lines calls f with each line, its end cut off, which it is to read up to its end; what it leaves is unread.
func (c *cutter) lines(f func(line string)) {
	for c.at < len(c.data) {
		end, next := len(c.data), len(c.data)
		if i := bytes.IndexByte(c.data[c.at:], '\n'); i >= 0 {
			end, next = c.at+i, c.at+i+1
		}
		if end > c.at && c.data[end-1] == '\r' {
			end--
		}
		if line := string(c.data[c.at:end]); strings.TrimSpace(line) != "" {
			f(line)
			c.value(string(c.data[c.at:end]), rule{}, "line")
		}
		c.keep(next)
	}
}

// value ends the part of a field's value, which v is, and keeps the blanks around it, which place a line among others.
func (c *cutter) value(v string, r rule, place string) {
	begin := c.at
	lead, tail := 0, len(v)
	for lead < tail && blank(v[lead]) {
		lead++
	}
	for tail > lead && blank(v[tail-1]) {
		tail--
	}
	c.keep(begin + lead)
	c.to(begin+tail, r, place)
	c.keep(begin + len(v))
}

// without ends the part of a text v, less what re finds in it, which is dropped.
func (c *cutter) without(re *regexp.Regexp, v string, r rule, place string) {
	begin := c.at
	for _, m := range re.FindAllStringIndex(v, -1) {
		c.to(begin+m[0], r, place)
		c.to(begin+m[1], rule{kind: drop}, place)
	}
	c.to(begin+len(v), r, place)
}

func blank(b byte) bool   { return b == ' ' || b == '\t' }
func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isHex(b byte) bool   { return isDigit(b) || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F' }
func alnum(b byte) bool   { return isDigit(b) || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }
