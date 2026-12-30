// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bufio"
	"bytes"
	"mime"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/internal/rules"
)

// fieldKind is what stands beside a value says of it.
type fieldKind uint8

const (
	fieldSecret  fieldKind = iota // a credential, by its name or what it is paired with
	fieldSetting                  // the value of a setting that a registry types Password
	fieldAccount                  // a user's name
)

// field is a value of a request's body that something beside it tells the kind of.
type field struct {
	kind        fieldKind
	name, value string
	start, end  int  // where it is written, a JSON string's quotes included
	quoted      bool // it is written as JSON writes a string or a number
	number      bool
	size        int  // the length its redaction tells
	loose       bool // nothing says where the value ends
	path        []string
	index       []bool
}

// open says whether the field holds a credential that is not redacted.
func (f field) open() bool { return f.kind != fieldAccount && f.value != "" && !f.marked() }

// marked says whether the value is a redaction, whatever quotes, brackets or equals signs are left around it.
func (f field) marked() bool { return credential.Marked(strings.Trim(f.value, `"'=()[]{}`)) }

// credField says whether a member or a form field of a request's body is a credential's by its name: as an answer's member
// would be, or by a word that only a request's is read for.
func credField(name string) bool { return credential.Named(credential.Field, name) || credMember(name) }

// userName says whether a field's name says that it holds an account's.
func userName(name string) bool {
	plain := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(name))
	return slices.Contains([]string{"username", "user", "userid", "login", "loginname", "account", "accountname"}, plain)
}

// maxNested is how many bodies deep a request's is read for its fields: a part of a multipart body, and one in it.
const maxNested = 2

// fields are the fields of a request's body, or of a part of one that the client named name, of the media type typ: a
// part's name, each member of JSON as far as it reads, each part, each pair of a form, and the lines and pairs of a text.
func (a *attrIndex) fields(name, typ string, data []byte, depth int) []field {
	whole := field{name: name, value: string(data), end: len(data), size: len(data)}
	switch {
	case credField(name):
		return []field{whole}
	case startsJSON(string(data)):
		return a.jsonFields(data)
	case userName(name) && !strings.HasPrefix(whole.value, "/"):
		whole.kind = fieldAccount
		return []field{whole}
	}
	media, params, _ := mime.ParseMediaType(typ)
	if boundary := boundaryOf(media, params["boundary"], data); boundary != "" && depth < maxNested {
		var out []field
		for _, p := range partsOf(data, boundary) {
			head, _ := textproto.NewReader(bufio.NewReader(bytes.NewReader(p.head))).ReadMIMEHeader()
			for _, f := range a.fields(partName(head.Get("Content-Disposition")), head.Get("Content-Type"),
				data[p.at:p.end], depth+1) {
				f.start, f.end = f.start+p.at, f.end+p.at
				out = append(out, f)
			}
		}
		return out
	}
	if !utf8.Valid(data) {
		return nil
	}
	if form := media == "application/x-www-form-urlencoded"; form || formShape.Match(data) {
		return a.formFields(string(data), form)
	}
	return textFields(string(data))
}

// jsonFields are the fields of a JSON document as far as it reads.
func (a *attrIndex) jsonFields(data []byte) []field {
	var out []field
	beside := a.told(data, false, true)
	_ = eachJSONString(data, func(js rules.Leaf) error {
		if js.Name || len(js.Names) == 0 {
			return nil
		}
		f := field{name: memberOf(js.Names, js.Index), value: string(data[js.Start:js.End]), start: js.Start, end: js.End,
			quoted: true, number: js.Number}
		if !js.Number {
			f.value = rules.Unquote(data[js.Start:js.End])
		}
		f.size = len(f.value)
		switch by := beside[js.Start]; {
		case credField(f.name), by == toldPair:
		case by != 0:
			f.kind = fieldSetting
		case userName(f.name) && !js.Number && !strings.HasPrefix(f.value, "/"):
			f.kind = fieldAccount
		default:
			return nil
		}
		f.path, f.index = slices.Clone(js.Names), slices.Clone(js.Index)
		out = append(out, f)
		return nil
	})
	return out
}

// dispositionName is the name a Content-Disposition gives its part, which is not the name of a file.
var dispositionName = regexp.MustCompile(`(?i)(?:^|[;\s])name\*?=(?:"((?:[^"\\]|\\.)*)"|([^;\s]+))`)

func partName(disposition string) string {
	if m := dispositionName.FindStringSubmatch(disposition); m != nil {
		return m[1] + m[2]
	}
	return ""
}

// boundaryOf is the boundary of a multipart body, empty for a body that is none: the one its type gives, else that of its
// first line where a part's head follows it.
func boundaryOf(media, given string, data []byte) string {
	if strings.HasPrefix(media, "multipart/") && given != "" {
		return given
	}
	line, rest, _ := bytes.Cut(data, []byte("\n"))
	first, ok := strings.CutPrefix(strings.TrimRight(string(line), " \t\r"), "--")
	if !ok || !strings.HasPrefix(media, "multipart/") && !bytes.HasPrefix(bytes.ToLower(rest), []byte("content-")) {
		return ""
	}
	return first
}

// bodyPart is a part of a multipart body: its head, and where its content stands.
type bodyPart struct {
	head    []byte
	at, end int
}

// partsOf are the parts of a multipart body, the last as far as it goes. The standard library's reader does not say where a
// part stands, and gives none of one that is cut short.
func partsOf(data []byte, boundary string) []bodyPart {
	var out []bodyPart
	open := -1 // where the open part's head starts
	take := func(end int) {
		if open < 0 {
			return
		}
		in := data[open:max(open, end)]
		if blank := blankLine.FindIndex(in); blank != nil {
			head := slices.Concat(bytes.TrimLeft(in[:blank[0]], "\r\n"), []byte("\r\n\r\n"))
			out = append(out, bodyPart{head, open + blank[1], open + len(in)})
		}
		open = -1
	}
	for at := 0; at < len(data); {
		end := len(data)
		if i := bytes.IndexByte(data[at:], '\n'); i >= 0 {
			end = at + i
		}
		line, ok := bytes.CutPrefix(data[at:end], []byte("--"+boundary))
		line = bytes.TrimRight(line, " \t\r")
		if last := string(line) == "--"; ok && (last || len(line) == 0) {
			take(len(bytes.TrimSuffix(bytes.TrimSuffix(data[:at], []byte("\n")), []byte("\r"))))
			if last {
				return out
			}
			open = at + len(bytes.TrimRight(data[at:end], "\r")) // so a part with no head has its blank line
		}
		at = end + 1
	}
	take(len(data))
	return out
}

var blankLine = regexp.MustCompile(`\r?\n\r?\n`)

// formShape is the form of an urlencoded body, whatever its type says: names and values with no blank in them.
var formShape = regexp.MustCompile(`^[^\s=&<>{}"]+=[^\s&]*(?:&[^\s=&]*(?:=[^\s&]*)?)*\s*$`)

// formFields are the fields of an urlencoded form. One whose value is JSON goes whole when that holds a credential. said
// tells that the body's type calls it a form: without it a value may stand as it is written, too.
func (a *attrIndex) formFields(data string, said bool) []field {
	var out []field
	var named []field // fields called name, which is a login's where a credential stands beside it
	secret := false
	end := len(strings.TrimRight(data, blanks))
	for at := 0; at < end; {
		next := until(data, at, end, "&", false)
		written, _ := unescapedIn(data[at:min(until(data, at, next, "=", false), next)], true)
		eq := until(data, at, next, "=", false)
		if from := eq + 1; eq < next && from < next {
			raw := data[from:next]
			v, _ := unescapedIn(raw, true)
			f := field{name: written, value: v, start: from, end: next, size: len(v)}
			switch {
			case credField(written):
				secret, out = true, append(out, f)
				if !said && raw != v {
					f.value = raw
					out = append(out, f)
				}
			case userName(written):
				f.kind = fieldAccount
				out = append(out, f)
			case strings.EqualFold(written, "name"):
				f.kind = fieldAccount
				named = append(named, f)
			case startsJSON(v):
				for _, in := range a.jsonFields([]byte(v)) {
					in.start, in.end, in.quoted, in.path, in.index = from, next, false, nil, nil
					if in.kind != fieldAccount {
						in.size = next - from
					}
					out = append(out, in)
				}
			}
		}
		at = next + 1
	}
	if secret {
		out = append(out, named...)
	}
	return out
}

// textLine is a line of a text that gives one value a name.
var textLine = regexp.MustCompile(`(?m)^[ \t]*["']?([\w.\-]+)["']?[ \t]*[=:]{1,3}>?[ \t]*([^\r\n]+)`)

// textFields are the fields of a request's text: a credential's line to its end, then what stands as a pair in the others.
func textFields(data string) []field {
	var out []field
	for _, m := range textLine.FindAllStringSubmatchIndex(data, -1) {
		name, v := data[m[2]:m[3]], strings.TrimRight(data[m[4]:m[5]], " \t")
		f := field{name: name, start: m[4], end: m[4] + len(v)}
		if n := len(v); n > 1 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
			f.start, f.end, v = f.start+1, f.end-1, v[1:n-1]
		} else {
			f.loose = true
		}
		switch f.value, f.size = v, len(v); {
		case credField(name):
		case userName(name) && !strings.ContainsAny(v, " ,;&"):
			f.kind = fieldAccount
		default:
			continue
		}
		out = append(out, f)
	}
	seen := make(map[int]bool, len(out))
	for _, f := range out {
		seen[f.start] = true
	}
	either := func(name string) bool { return credField(name) || userName(name) }
	for _, p := range pairsIn(data, slices.Concat(pairWords, userWords), either, func(textPair) bool { return true }) {
		f := field{name: p.name, value: p.value, start: p.start, end: p.end, size: len(p.value), loose: p.loose}
		if !credField(p.name) {
			f.kind = fieldAccount
		}
		if seen[f.start] || f.kind == fieldAccount && (p.colon && !p.last || strings.HasPrefix(p.value, "/")) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// blankedAs is data with the credentials redacted among the fields that read finds in it. It reads again what it wrote, as what a
// redaction leaves beside it may read as the value of another field.
func blankedAs(data []byte, read func([]byte) []field) []byte {
	for range maxPasses {
		out := blanked(data, read(data))
		if bytes.Equal(out, data) {
			break
		}
		data = out
	}
	return data
}

// blanked is data with each credential of fs that is not redacted yet replaced by its redaction, a JSON one's quoted.
func blanked(data []byte, fs []field) []byte {
	fs = slices.Clone(fs)
	slices.SortStableFunc(fs, func(a, b field) int { return a.start - b.start })
	out := make([]byte, 0, len(data))
	at := 0
	for _, f := range fs {
		if f.start < at || f.kind == fieldAccount || f.marked() || f.value == "" && !f.quoted {
			continue
		}
		out = append(out, data[at:f.start]...)
		if r := redaction(f.size); f.quoted {
			out = appendQuoted(out, r)
		} else {
			out = append(out, r...)
		}
		at = f.end
	}
	return append(out, data[at:]...)
}

// noValues are the words by which a text says that a name has no value, or none it tells.
var noValues = []string{"null", "none", "nil", "true", "false", "yes", "no", "undefined",
	"basic", "bearer", "digest"}

// basicForm is a Basic credential, wherever it stands.
var basicForm = regexp.MustCompile(`(?i)\b(basic)[ \t]+([a-z0-9+/]{4,}={0,2})`)

// toldPairs are the credentials that t, a text of an answer or a string of any body, tells by a name beside them, in
// order, with each Basic credential. A plain word after a colon is one only where its clause ends with it: before more
// words it is prose.
func toldPairs(t string) []textPair {
	found := append(namedPairs(t), commandPairs(t)...)
	if hasFold(t, "basic") {
		for _, m := range basicForm.FindAllStringSubmatchIndex(t, -1) {
			if _, _, ok := basicCred(t[m[0]:m[1]]); ok {
				v := t[m[4]:m[5]]
				found = append(found, textPair{name: t[m[2]:m[3]], value: v, first: v, start: m[4], end: m[5]})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b textPair) int { return a.start - b.start })
	out := found[:0]
	for _, p := range found {
		if k := len(out) - 1; k >= 0 && p.start < out[k].end {
			out[k].end = max(out[k].end, p.end)
			out[k].value = t[out[k].start:out[k].end]
			continue
		}
		out = append(out, p)
	}
	return out
}

// schemes are the words that may stand before a credential, as in pairForm.
var schemes = map[string]bool{"basic": true, "bearer": true, "digest": true, "token": true}

// hasFold says whether t holds one of words, which are lower case, whatever the case. It is much faster than an expression, and
// every string of a run is asked.
func hasFold(t string, words ...string) bool { return indexFold(t, words...) >= 0 }

func indexFold(t string, words ...string) int {
	for i := range len(t) {
		for _, w := range words {
			if lower(t[i]) == w[0] && len(t)-i >= len(w) && strings.EqualFold(t[i:i+len(w)], w) {
				return i
			}
		}
	}
	return -1
}

func namedPairs(t string) []textPair {
	if !strings.ContainsAny(t, "=:<-[(") || !hasFold(t, pairWords...) {
		return nil
	}
	return pairsIn(t, pairWords, credMember, func(p textPair) bool {
		v := p.first
		if digits(v) && !secretNumber(p.name, v) || !credential.Named(credential.Member, p.name) &&
			!endsInWord(p.name) && !secretLike(v) {
			return false // a count, or a key's label
		}
		if schemes[strings.ToLower(v)] && credential.MarkedAt(strings.TrimLeft(t[p.end:], " \t")) > 0 {
			return false // what it says the scheme of is redacted already
		}
		return holdsWritten(v, 1) && !slices.Contains(noValues, strings.ToLower(v)) &&
			(!p.colon || p.last && (!rules.Setting(v) || passWords.MatchString(p.name)) || !plainWord(v))
	})
}

// blankPairs is t with each credential toldPairs finds redacted.
func blankPairs(t string) string { return swept{text: t}.withoutPairs().text }

// redactPairs is t with the values of pairs redacted.
func redactPairs(t string, pairs []textPair) string {
	var b strings.Builder
	last := 0
	for _, p := range pairs {
		b.WriteString(t[last:p.start])
		b.WriteString(redaction(len(p.value)))
		last = p.end
	}
	if last == 0 {
		return t
	}
	return b.String() + t[last:]
}

// withoutPairs is r with each credential that toldPairs finds in its text redacted. It comes after the sweep: a known secret of
// several words must go whole, and a pair has the first of them alone.
func (r swept) withoutPairs() swept {
	// Of a name within the value of another only a redaction may be left, which the other then has for its value.
	for range maxPasses {
		pairs := toldPairs(r.text)
		if len(pairs) == 0 {
			break
		}
		r = r.without(pairs)
	}
	return r
}

func (r swept) without(pairs []textPair) swept {
	gone := make([][2]int, len(pairs))
	for i, p := range pairs {
		gone[i] = [2]int{p.start, p.end}
	}
	r.text = redactPairs(r.text, pairs)
	r.redacted += len(pairs)
	r.places = afterKeys(r.places, gone)
	var pseudo [][2]int
	k, shift := 0, 0
	for _, sp := range r.pseudo {
		for ; k < len(gone) && gone[k][1] <= sp[0]; k++ {
			shift += len(redaction(gone[k][1]-gone[k][0])) - (gone[k][1] - gone[k][0])
		}
		if k == len(gone) || sp[1] <= gone[k][0] {
			pseudo = append(pseudo, [2]int{sp[0] + shift, sp[1] + shift})
		}
	}
	r.pseudo = pseudo
	return r
}

// serialForm is a text that follows a serial number's label: what stands between, and the text.
var serialForm = regexp.MustCompile(`(?:(?i:s/n|service[ _-]?tag|sernum|serial(?:[ _-]?(?:number|num|no|nr))?\.?)|` +
	`(?:\b|_)(?i:sn)|[a-z]S[Nn])` +
	`\\*["'\]]?((?:[ \t]*\((?i:s/?n)\))?(?:[ \t]+(?i:of|for)[ \t]+[\w.\-]+)?[ \t.]*(?:#?[ \t]*[:=|>]|#|is\b)?[ \t]*)` +
	`\\*["'\[(<]?([A-Za-z0-9][A-Za-z0-9_-]*)`)

// serialSign is what says between a label and a text that the text is what the label names.
var serialSign = regexp.MustCompile(`[:=|>#]|\bis\b`)

// baud is the speed of a serial line, with its other settings or not.
var baud = regexp.MustCompile(`^(?:1200|2400|4800|9600|19200|38400|57600|115200|230400|460800|921600)(?i:[noe][78][12]?)?$`)

// toldSerials are the serial numbers that t tells by a label before them. After a blank alone, as in prose, one has to look more
// like one.
func toldSerials(t string) []string {
	if !hasFold(t, "sn", "s/n", "ser") {
		return nil
	}
	var out []string
	for _, m := range serialForm.FindAllStringSubmatch(t, -1) {
		v := strings.TrimRight(m[2], "_-")
		if m[1] == "" && strings.HasSuffix(m[0], m[2]) && alnum(m[0][len(m[0])-len(m[2])-1]) {
			continue // one word, as a part number that starts with SN is
		}
		if serialLike(v) && (serialSign.MatchString(m[1]) || mixed(v) && v == strings.ToUpper(v)) {
			out = append(out, v)
		}
	}
	return out
}

// serialLike says whether v may be a serial number: six letters and digits or more, two digits or more among them, not one
// character alone, and no speed of a line, no date and no address, which has a class of its own.
func serialLike(v string) bool {
	digits := len(v) - len(strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return -1
		}
		return r
	}, v))
	_, shaped := rules.Shaped(v)
	return digits >= 2 && strings.Trim(v, v[:1]) != "" && holdsWritten(v, 6) && !shaped &&
		!baud.MatchString(v) && !rules.Setting(v)
}
