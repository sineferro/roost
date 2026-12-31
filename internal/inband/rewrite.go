// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/scan"
)

// address is an IP address with the zeros that pad its octets cut off.
func address(v string) string {
	if plain, ok := identity.Unpad(v); ok {
		return plain
	}
	return v
}

// dotted says whether a shape is four numbers with dots, which are a version as often as an address.
func dotted(v string, s shape) bool { return s.form == formIP && !strings.Contains(v[s.at:s.end], ":") }

// own says whether a shape in a text of this kind is of the text's own: of a version, or of a part's number.
func (k kind) own(v string, s shape) bool {
	switch k {
	case version:
		return dotted(v, s) || strings.Trim(v[s.at:s.end], "0123456789") == ""
	case partNumber:
		return hwid.Hex(v[s.at:s.end]) == lower(v[s.at:s.end]) &&
			(s.at > 0 && alnum(v[s.at-1]) || s.end < len(v) && alnum(v[s.end]))
	}
	return false
}

// placeholder says whether a field of a class holds nothing. A name may be all zeros.
func placeholder(listed func(string) bool, class identity.Class, v string) bool {
	return class != identity.Name && (strings.Trim(v, " .0-:xX") == "" || strings.Trim(v, " .fF-:") == "") || dmiAbsent[v] ||
		credential.Marked(v) ||
		listed != nil && listed(v)
}

// dmiAbsent are the words that dmidecode has for a text that is not there.
var dmiAbsent = wordSet("", "Not Specified", "Not Present", "Not Provided", "Not Settable", "Unspecified", "<BAD INDEX>",
	"<OUT OF SPEC>", "localhost", "localhost.localdomain", "computer")

func valueOf(p part, data []byte) string {
	if p.quoted {
		return unquote(data[p.at:p.end])
	}
	return string(data[p.at:p.end])
}

// Mark puts the pseudonyms of the serial numbers in list into drawn, in place of those that package identity drew. Each has
// a form of its own, so that Check can tell it from an original, which one in the original's shape cannot be.
func Mark(key []byte, list []identity.Original, drawn []string) {
	taken, known := map[string]bool{}, map[string]string{}
	for i, o := range list {
		if o.Class != identity.Serial {
			continue
		}
		prefix := markedSerial
		if o.Shaped {
			prefix = markedID
		}
		of := prefix + canon(o.Value)
		for n := 0; known[of] == ""; n++ {
			h := hmac.New(sha256.New, key)
			h.Write(identity.Message("inband", prefix, canon(o.Value), strconv.Itoa(n)))
			sum := hex.EncodeToString(h.Sum(nil))
			p := prefix + sum[:8]
			if !o.Shaped { // in two groups, as twelve digits in one are a MAC address's
				p = prefix + sum[:6] + "-" + sum[6:12]
			}
			if !taken[p] {
				taken[p], known[of] = true, p
			}
		}
		drawn[i] = known[of]
	}
}

const (
	markedSerial = "serial-"
	markedID     = "5a5a5a5a"
)

// Writer writes files with their originals replaced.
type Writer struct {
	placeholder func(string) bool
	macs        map[string]string
	uuids       map[string]string
	ids         map[string]string
	ips         map[string]string
	named       map[string]string // serial numbers and names, in lower case
	domains     map[string]string
	by          *replace.Replacer // finds the serial numbers and names in a text
}

// NewWriter is a writer of the pseudonyms drawn for list.
func NewWriter(list []identity.Original, drawn []string, listed func(string) bool) (*Writer, error) {
	w := &Writer{placeholder: listed, macs: map[string]string{}, uuids: map[string]string{}, ids: map[string]string{},
		ips: map[string]string{}, named: map[string]string{}, domains: map[string]string{}}
	var values []replace.Value
	for i, o := range list {
		switch {
		case o.Class == identity.MAC:
			w.macs[hwid.Hex(o.Value)] = hwid.Hex(drawn[i])
		case o.Class == identity.UUID:
			w.uuids[hwid.Hex(o.Value)] = hwid.Hex(drawn[i])
		case o.Class == identity.IP:
			w.ips[o.Value] = drawn[i]
		case o.Class == identity.Serial && o.Shaped:
			w.ids[hwid.Hex(o.Value)] = drawn[i]
		case o.Domain:
			w.domains[lower(o.Value)] = drawn[i]
		case o.Class == identity.Serial:
			w.named[canon(o.Value)] = drawn[i]
		case o.Class == identity.Name:
			w.named[lower(o.Value)] = drawn[i]
		}
	}
	for i, o := range list {
		if text, within := swept(o); text != "" {
			values = append(values, replace.Value{Kind: string(o.Class), Text: text, Within: within,
				Write: func(string) string { return drawn[i] }})
		}
	}
	var err error
	w.by, err = replace.New(values, replace.Options{})
	return w, err
}

// swept is what is looked for of a serial number or a name, and whether it is replaced within a longer word too. A serial number
// that is a short number is not looked for, nor is a short name or a serial number of letters that is a word of the tools'.
func swept(o identity.Original) (text string, within bool) {
	switch {
	case o.Class == identity.Serial && !o.Shaped:
		if v := canon(o.Value); distinct(v) || len(v) >= minText && strings.Trim(v, "0123456789") != "" && !outputWord(v) {
			return v, distinct(v)
		}
	case o.Class == identity.Name:
		// Two digits of a hexadecimal number are a revision or an address as often as a name.
		v := lower(o.Value)
		if len(v) >= minText ||
			len(v) > 1 && strings.Trim(v, "0123456789") != "" && (len(v) > 2 || hwid.Hex(v) != v) && !outputWord(v) {
			return v, distinct(v)
		}
	}
	return "", false
}

// name is the pseudonym of a serial number or a name, one with a domain that of its host and that of its domain.
func (w *Writer) name(v string) (string, bool) {
	if r, ok := w.named[canon(v)]; ok {
		return r, true
	}
	v = lower(v)
	if r, ok := w.named[v]; ok {
		return r, true
	}
	host, domain, ok := fullName(v)
	if !ok || w.named[host] == "" || w.domains[domain] == "" {
		return "", false
	}
	return w.named[host] + "." + w.domains[domain], true
}

// fullName is a host's full name as its own and its domain's, either of which stands alone too. What follows the dot of a
// VLAN's interface is a number.
func fullName(v string) (host, domain string, ok bool) {
	host, domain, ok = strings.Cut(strings.TrimSuffix(v, "."), ".")
	return host, domain, ok && alnums(host) > 0 && strings.ContainsFunc(domain, unicode.IsLetter)
}

// minText is the least characters of a serial number that is looked for, and of a name whatever it is.
const minText = 4

// minDistinct is the least characters of an original that stands in a longer word only as itself.
const minDistinct = 6

// distinct says whether an original of letters and digits, or of digits alone, is long enough to be no other word's part.
func distinct(v string) bool {
	return len(v) >= minDistinct && strings.ContainsAny(v, "0123456789") || len(v) >= 2*minDistinct
}

// lower is v with its ASCII letters in lower case, byte for byte.
func lower(v string) string {
	b := []byte(v)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// Unread is a kind of text that a reader did not know, by its place and shape, and how often it was met.
type Unread struct {
	Place, Shape  string
	Length, Count int
}

// Result is what a file became.
type Result struct {
	Data     []byte
	Redacted int // the parts redacted, those unread too
	// Unread are in the order first met, and past maxUnread one of no place counts the rest.
	Unread []Unread
	// UnreadBytes are the bytes of all the unread parts.
	UnreadBytes int
	// Kept are the texts for a person to read, in the order first met, and past the bounds one of no field counts the rest.
	Kept      []Kept
	keptBytes int
}

// maxUnread bounds what is told of a file's unread parts.
const maxUnread = 1000

// Write is a file with every original replaced.
func (w *Writer) Write(tool Tool, data []byte) (*Result, error) {
	r := &Result{Data: make([]byte, 0, len(data))}
	told, kept := map[Unread]int{}, map[[2]string]int{}
	err := split(tool, data, func(p part) {
		raw := data[p.at:p.end]
		if p.kind == fixed {
			r.Data = append(r.Data, raw...)
			return
		}
		v := valueOf(p, data)
		out := w.part(p, v)
		if p.kind == unread && !credential.Marked(v) {
			u := Unread{Place: p.place, Shape: shapeOf(v), Length: len(v)}
			if _, ok := told[u]; !ok && len(told) >= maxUnread {
				u = Unread{}
			}
			if _, ok := told[u]; !ok {
				told[u] = len(r.Unread)
				r.Unread = append(r.Unread, u)
			}
			r.Unread[told[u]].Count++
			r.UnreadBytes += len(v)
		}
		if p.kind.isText() && free(tool, p.place, out) {
			r.keep(kept, p.place, out)
		}
		r.Redacted += strings.Count(out, "<redacted:") - strings.Count(v, "<redacted:")
		switch {
		case out == v:
			r.Data = append(r.Data, raw...)
		case p.quoted:
			r.Data, _ = jsontext.AppendQuote(r.Data, strings.ToValidUTF8(out, string(utf8.RuneError)))
		default:
			r.Data = append(r.Data, out...)
		}
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// part is what the value v of a part becomes.
func (w *Writer) part(p part, v string) string {
	switch p.kind {
	case text, version, partNumber, public:
		return w.text(v, p.kind)
	case field, unsure:
		if p.kind == field && placeholder(w.placeholder, p.class, v) {
			return v
		}
		return w.value(v)
	}
	return redacted(v)
}

// value is the pseudonym of an original that v is all of, or a redaction.
func (w *Writer) value(v string) string {
	if r, ok := w.name(v); ok {
		return r
	}
	if s, ok := whole(v); ok {
		return w.shape(v, s)
	}
	return redacted(v)
}

func redacted(v string) string {
	if credential.Marked(v) {
		return v
	}
	return credential.Redaction(len(v))
}

// text is v with what is a site's own by its label or its form, each original and each shape in it replaced.
func (w *Writer) text(v string, k kind) string {
	// A URL goes whole, as looseIn finds it, and not first what is a login in it.
	noLogins := func(string) []replace.Match { return nil }
	out := w.by.Under(replace.Options{Logins: noLogins, Also: func(t string) (found []replace.Match) {
		for _, l := range looseIn(t, k != public, w.placeholder) {
			found = append(found, replace.Match{Start: l.at, End: l.end, Now: w.value(t[l.at:l.end])})
		}
		for _, s := range shapesIn(t) {
			now := w.shape(t, s)
			if k.own(t, s) && credential.Marked(now) { // a known one is no version's
				continue
			}
			found = append(found, replace.Match{Start: s.at, End: s.end, Now: now})
		}
		return found
	}}).Text(v).Text
	if out == v {
		return v
	}
	// What was written may join what is left beside it to a run of base64, or part it from what hid an address.
	for _, s := range slices.Backward(addressesIn(out)) {
		if s.form == formOther || !drawnAddress(address(out[s.at:s.end])) && !k.own(out, s) {
			out = out[:s.at] + credential.Redaction(s.end-s.at) + out[s.end:]
		}
	}
	return out
}

// shape is what a shape in v is written as: the pseudonym of its original in its own notation, or a redaction.
func (w *Writer) shape(v string, s shape) string {
	old := v[s.at:s.end]
	digits, ok := "", false
	switch s.form {
	case formMAC:
		digits, ok = w.macs[s.digits]
	case formUUID:
		digits, ok = w.uuids[s.digits]
	case formID64:
		digits, ok = w.id64(s.digits)
	case formPort:
		if digits, ok = w.id64(s.digits[24:]); ok {
			digits = portPrefix(s.digits[:24]) + digits
		}
	case formIP:
		if a, _, _, parsed := identity.ParseAddr(address(old)); parsed {
			if r, found := w.ips[a.String()]; found {
				return r
			}
		}
	}
	if !ok {
		return credential.Redaction(len(old))
	}
	return hwid.Overwrite(old, digits)
}

func (w *Writer) id64(id string) (string, bool) {
	mac, write, ok := macIn(id, func(m string) bool { return w.macs[m] != "" })
	if ok && w.macs[mac] != "" {
		return write(w.macs[mac]), true
	}
	r, ok := w.ids[id]
	return r, ok
}

// portPrefix is what stands before the GUID of an InfiniBand port: the queue pair, which is of one boot, as zeros, and the
// prefix of the subnet, which a site may choose, kept where it is the one that every subnet begins with.
func portPrefix(digits string) string {
	const link = "fe80000000000000"
	if digits[8:] == link {
		return "00000000" + link
	}
	return "00000000" + markedID + markedID
}

// shapeOf is the shape of a text's first bytes.
func shapeOf(v string) string {
	const maxShape = 40
	return scan.Shape(v[:min(len(v), maxShape)])
}
