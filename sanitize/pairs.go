// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"regexp"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
)

// textPair is a value that stands in a text beside a name: an assignment, a command's option or an element of XML.
type textPair struct {
	name, value string
	first       string // the value's first word, which tells what kind of value it is
	start, end  int
	colon       bool // it is an assignment by a colon, which prose has as well
	last        bool // nothing of its clause follows its first word
	loose       bool // nothing says where it ends, so it may hold more than the credential
}

var (
	// pairHead is a name and what stands before its value: an element of XML with its value, whose end may be cut off, the name
	// and the value among an element's attributes, an option, an assignment, or a bracket right after a name.
	pairHead = regexp.MustCompile(`(?i)<(?:[\w.\-]+:)?([\w.\-]+)((?:\s[^<>]*)?)>(?:<!\[CDATA\[)?` +
		`(?:([^<]+?)(?:\]\]>)?</|([^<\s]+)[ \t]*(?:\r?\n|\z))` +
		`|\bname=\\*["']([^"'<>\\\r\n]+)\\*["'][ \t]+value=` +
		`|(?:^|[^\w\-])--?([a-z][\w\-]*)[ \t]+` +
		`|([a-z][\w.\-]*)(` + pairWord + `{0,3})\\*["'\]]?[ \t]*([=:]{1,3}>?)[ \t]*(?:(?:basic|bearer|digest|token)[ \t]+)?` +
		`|([a-z][\w.\-]*)[(\[]`)
	// attrName is the name that an element gives in an attribute.
	attrName = regexp.MustCompile(`(?i)\sname=\\*["']([^"'\\]+)`)
	// nextPair is the start of another pair after a value.
	nextPair = regexp.MustCompile(`(?i)[ \t,;&|]["'{(\[]*-{0,2}\\*["']?[a-z_$][\w.\-]*\\*["']?[ \t]*(?:=[ \t]*[^=\s]|:[ \t\\"'])`)
	// commandForm is a command with a password in an option whose name does not tell of one.
	commandForm = regexp.MustCompile(`(?i)\bipmitool\b[^\r\n]*?[ \t]((?-i:-P))[ \t]*|\b(sshpass)[ \t]+(?-i:-p)[ \t]*` +
		`|\bcurl\b[^\r\n]*?[ \t](-u|--user|--proxy-user)[ \t=]*["']?[^\s:"']+:`)

	// pairWords are what every name that reads as a credential's holds one of.
	pairWords = []string{"pass", "pw", "secret", "community", "token", "credential", "authorization", "psk", "key", "cookie"}
	// userWords are what every name that userName takes holds one of.
	userWords = []string{"user", "login", "account"}
	// passWords are those of pairWords that a person's choice of word stands under, one of the vocabulary's too: "Token: Enabled"
	// tells of a state. It may hold blanks and any sign.
	passWords = regexp.MustCompile(`(?i)pass|pwd?|secret|community|psk|credential`)
)

// pairWord is a word that may stand between a password's name and the sign after it.
const pairWord = `(?:[ \t]+(?:string|name|value|is|\([^()\r\n]{1,24}\)|(?:for|of)(?:[ \t]+(?:the|user|account))?[ \t]+[\w.@\-]+))`

// maxReading is the longest value that is looked for elsewhere with all that follows it on its line.
const maxReading = 256

// pairsIn are the pairs of t whose name cred says is a credential's and whose value take takes, but for redactions. Each
// such name holds one of words, so what has none is passed over, as the expression is slow.
func pairsIn(t string, words []string, cred func(string) bool, take func(textPair) bool) []textPair {
	var out []textPair
	r := valueReader{t: t}
	word := -1
	for at := 0; at < len(t); {
		if at > word {
			n := indexFold(t[at:], words...)
			if n < 0 {
				break
			}
			word = at + n
			at = pairStart(t, at, word)
		}
		m := pairHead.FindStringSubmatchIndex(t[at:])
		if m == nil {
			break
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += at
			}
		}
		p, next, ok := r.pair(m, cred)
		if at = next; ok && p.value != "" && !credential.Marked(p.value) && take(p) {
			out = append(out, p)
			at = p.end
		}
	}
	return out
}

// pairStart is where in t, from at on, a pair may start whose name has a word at word: with the text that no blank parts
// from it, or with the element that it is an attribute of.
func pairStart(t string, at, word int) int {
	before := t[at:word]
	if i := strings.LastIndexByte(before, '<'); i > strings.LastIndexByte(before, '>') {
		return at + i
	}
	return at + strings.LastIndexAny(before, blanks) + 1
}

// pair is the pair that m, a match of pairHead, starts. next is where to look for others when it is none.
func (r *valueReader) pair(m []int, cred func(string) bool) (p textPair, next int, ok bool) {
	t, end := r.t, m[1]
	is := func(group int) bool {
		if m[2*group] < 0 {
			return false
		}
		p.name, next = t[m[2*group]:m[2*group+1]], m[2*group+1]
		return true
	}
	switch {
	case is(1):
		if a := attrName.FindStringSubmatch(t[m[4]:m[5]]); a != nil && cred(a[1]) {
			p.name = a[1]
		}
		if !cred(p.name) {
			return p, next, false
		}
		i := 6
		if m[i] < 0 {
			i = 8
		}
		p.start, p.end = m[i], m[i+1]
		p.value = t[p.start:p.end]
		p.first = p.value
		return p, next, true
	case is(5):
		ok = cred(p.name)
		p = r.value(p, end, ok && passWords.MatchString(p.name))
	case is(6):
		if ok = cred(p.name); ok {
			p = r.word(p, end)
		}
	case is(7):
		free := passWords.MatchString(p.name)
		if ok = cred(p.name) && !senseKey(t[:next]) && (free || m[16] == m[17]); !ok {
			break
		}
		p.colon = !strings.Contains(t[m[18]:m[19]], "=")
		if m[14] > 0 && t[m[14]-1] == '-' {
			p = r.word(p, end)
		} else {
			p = r.value(p, end, free)
		}
	case is(10):
		if ok = cred(p.name) && passWords.MatchString(p.name); ok {
			p = r.value(p, end-1, false)
			ok = !p.loose && mixed(p.value) && !strings.ContainsAny(p.value, blanks)
		}
	}
	return p, next, ok
}

var unjoined = strings.NewReplacer(" ", "", "_", "", "-", "")

// senseKey says whether t ends in the name of what a drive says went wrong.
func senseKey(t string) bool {
	t = strings.ToLower(t[max(0, len(t)-len("sense key")):])
	return strings.HasSuffix(unjoined.Replace(t), "sensekey")
}

// valueReader reads the values of one text. It keeps what it found last, so that a line with many names is not read to its end
// for each.
type valueReader struct {
	t      string
	line   lastFound
	next   lastFound
	words  lastFound
	quotes [2][4]lastFound // by the quote and the signs that escape it
	closes [4]lastFound    // by the bracket
}

// lastFound is a place found: whoever looks from between from and to finds the same.
type lastFound struct{ from, to int }

func (l *lastFound) find(at int, look func() int) int {
	if at < l.from || at > l.to || l.to == 0 {
		l.from, l.to = at, look()
	}
	return l.to
}

func (r *valueReader) lineEnd(at int) int {
	return r.line.find(at, func() int {
		if i := strings.IndexAny(r.t[at:], "\r\n"); i >= 0 {
			return at + i
		}
		return len(r.t)
	})
}

// pairEnd is where the value at at ends when only another pair or the line's end can say so.
func (r *valueReader) pairEnd(at int) int {
	return r.next.find(at, func() int {
		end := r.lineEnd(at)
		if m := nextPair.FindStringIndex(r.t[at:end]); m != nil {
			return at + m[0]
		}
		return end
	})
}

// wordEnd is the end of the word at at, a word of any signs.
func (r *valueReader) wordEnd(at int) int {
	return r.words.find(at, func() int {
		if i := strings.IndexAny(r.t[at:], blanks); i >= 0 {
			return at + i
		}
		return len(r.t)
	})
}

// tight are the signs that no token or key holds.
const tight = " \t\r\n\f\v,;&|\"'<>()[]{}\\"

// value reads the value of p at at. One in quotes or brackets ends with them. free says that any other may hold any sign: it ends
// before the next pair, or with the line.
func (r *valueReader) value(p textPair, at int, free bool) textPair {
	t := r.t
	start, end, ok := r.quoted(at)
	if ok {
		return r.closed(p, start, end)
	}
	at = start // after a quote that nothing closes
	n := credential.MarkedAt(t[at:])
	start, end, ok = at, at+n, n > 0
	if !ok {
		start, end, ok = r.bracketed(at)
	}
	if ok {
		angled := t[at] == '<'
		if free && angled && end > start { // a known part of the value may have gone already
			if stop := min(r.pairEnd(at), r.wordEnd(end)); stop > end && strings.ContainsFunc(t[end:stop], alphanumeric) {
				return r.freely(p, at)
			}
		}
		p.loose = angled
		return r.closed(p, start, end)
	}
	if free {
		return r.freely(p, at)
	}
	end = len(t)
	if i := strings.IndexAny(t[at:], tight); i >= 0 {
		end = at + i
	}
	return r.closed(p, at, end)
}

// word reads the value of an option, which is one word or in quotes.
func (r *valueReader) word(p textPair, at int) textPair {
	start, end, ok := r.quoted(at)
	if !ok {
		start, end = at, at+len(strings.TrimRight(r.t[at:r.wordEnd(at)], `,;"'`))
	}
	if strings.HasPrefix(r.t[start:end], "<") {
		end = start // a redaction, or what a command's help writes for a value
	}
	return r.closed(p, start, end)
}

func (r *valueReader) closed(p textPair, start, end int) textPair {
	p.start, p.end = start, end
	p.value = r.t[start:end]
	p.first = strings.Trim(p.value, "<>")
	p.last = r.endsClause(end) || start > 0 && (r.t[start-1] == '"' || r.t[start-1] == '\'')
	return p
}

func (r *valueReader) endsClause(at int) bool {
	rest := strings.TrimLeft(r.t[at:], " \t\"'")
	return rest == "" || strings.IndexByte("\r\n,;", rest[0]) >= 0
}

func (r *valueReader) freely(p textPair, at int) textPair {
	stop := r.pairEnd(at)
	const between = " \t,;&|"
	p.value = strings.TrimRight(r.t[at:stop], between)
	for _, b := range []string{"()", "[]", "{}"} { // of what stands around the pair
		if strings.HasSuffix(p.value, b[1:]) && !strings.Contains(p.value, b[:1]) {
			p.value = strings.TrimRight(p.value, b[1:]+between)
		}
	}
	p.start, p.end, p.loose = at, at+len(p.value), true
	p.first = strings.TrimRight(r.t[at:min(r.wordEnd(at), p.end)], ".,:;!?)]}>\"'&|\\")
	p.last = at+len(p.first) == p.end || r.endsClause(at+len(p.first))
	return p
}

// quoted is where the value in quotes at at stands, whatever number of signs escapes them. A quote that a letter or a digit
// follows is part of the value. Where nothing closes it, start is after the quote.
func (r *valueReader) quoted(at int) (start, end int, ok bool) {
	t := r.t
	i := at
	for i < len(t) && t[i] == '\\' {
		i++
	}
	if i == len(t) || t[i] != '"' && t[i] != '\'' {
		return at, 0, false
	}
	quote, depth := t[i], i-at
	start = i + 1
	look := func() int {
		line, escapes := r.lineEnd(start), 0
		for k := start; k < line; k++ {
			if t[k] == '\\' {
				escapes++
				continue
			}
			// One with fewer signs before it closes a text around this one.
			if t[k] == quote && (escapes < depth || escapes%(2*(depth+1)) == depth && freeAt(t, k+1)) {
				return k
			}
			escapes = 0
		}
		return line
	}
	var k int
	if depth < len(r.quotes[0]) {
		k = r.quotes[quote&1][depth].find(start, look)
	} else {
		k = look()
	}
	if k == len(t) || t[k] != quote {
		return start, 0, false
	}
	for end = k; end > start && t[end-1] == '\\' && k-end < depth; end-- {
	}
	return start, end, true
}

// bracketed is where the value in brackets at at stands. Pairs in brackets are read by themselves, and a word in angle brackets
// says what would stand there.
func (r *valueReader) bracketed(at int) (start, end int, ok bool) {
	t := r.t
	if at == len(t) {
		return 0, 0, false
	}
	k := strings.IndexByte("[({<", t[at])
	if k < 0 {
		return 0, 0, false
	}
	i := r.closes[k].find(at+1, func() int {
		line := r.lineEnd(at)
		for i := at + 1; i < line; i++ {
			if t[i] == "])}>"[k] && freeAt(t, i+1) {
				return i
			}
		}
		return line
	})
	if i == len(t) || t[i] != "])}>"[k] {
		return 0, 0, false
	}
	in := strings.TrimLeft(t[at+1:i], blanks)
	pairs := k == 2 && strings.HasPrefix(strings.TrimLeft(in, `\`), `"`) || nextPair.MatchString(" "+in)
	if pairs || k == 3 && (!strings.ContainsAny(in, "0123456789") || strings.ContainsAny(in, "=:<")) {
		return at, at, true
	}
	if start, end, ok := r.quoted(i - len(in)); ok {
		return start, end, true // the first of a list
	}
	if k == 3 {
		return at, i + 1, true // what is written for the value stands in such brackets itself
	}
	return at + 1, i, true
}

// commandPairs are the passwords in the options of commands.
func commandPairs(t string) []textPair {
	if !hasFold(t, "ipmitool", "sshpass", "curl") {
		return nil
	}
	var out []textPair
	r := valueReader{t: t}
	for _, m := range commandForm.FindAllStringSubmatchIndex(t, -1) {
		i := 2
		for m[i] < 0 {
			i += 2
		}
		if p := r.word(textPair{name: t[m[i]:m[i+1]]}, m[1]); holdsWritten(p.value, 1) && !credential.Marked(p.value) {
			out = append(out, p)
		}
	}
	return out
}

// candidates are what the credential of a value may be where nothing says where the value ends: its first word, that up to the
// first sign, and all of it.
func candidates(v string, loose bool) []string {
	if !loose {
		return []string{v}
	}
	first, _, _ := strings.Cut(v, " ")
	first = strings.Trim(first, `"'<>`)
	out := []string{first, strings.TrimRight(first, ".,:;!?)]}>\"'&|\\")}
	if i := strings.IndexAny(first, tight); i > 0 {
		out = append(out, first[:i])
	}
	if len(v) <= maxReading {
		out = append(out, v)
	}
	return out
}
