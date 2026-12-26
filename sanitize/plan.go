// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/instant"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

// plan is what the draws settled: the sweep, and what capture.json takes from them.
type plan struct {
	sw *sweeper
	// leaf is the new TLS leaf hash. When the leaf is a certificate the input holds, subject and issuer are the
	// regenerated one's; otherwise they are empty and rebuilt from pseudonymised parts.
	leaf, subject, issuer string
	// regenerated holds the SHA-256 of each certificate the sanitizer wrote, the only ones its scan exempts.
	regenerated map[string]bool
	// words are the pseudonyms of the word originals, which no sweep replaces; wordParts are the names that hold a
	// word as a part.
	words     map[identity.Original]string
	wordParts map[identity.Original]bool
	// unshifted are the timestamps that a rule classed and a shift could not move, which are kept and listed for review.
	unshifted map[identity.Original]bool
	// shift moves the times that no rule classes.
	shift time.Duration
	// numbers are the number originals, and tokens the string originals that read as numbers, by value: a number
	// token is replaced when it is a number original and kept, and listed, when it is only a string's.
	numbers, tokens map[string]bool
	set             *rules.Set
	// drawn is the pseudonym of each collected original, in collection order.
	drawn []string
	// guids are the digits of the pseudonyms drawn for GUIDs but those of the sweep's own, which written adds.
	guids []string
	// vendor says whether a lower-case Model value is a name original left as the Model holds it.
	vendor func(string) bool
	// versions are the dotted tokens of the tree's version values, which the scan and collection take for no address.
	versions map[string]bool
	// common are the collector's, each redacted where a member named as a credential holds it alone.
	common map[string]bool
}

// versionQuad says whether v, a string standing at a member named member, holds a version's dotted quad outside a
// version member, where it is kept though it may be an address.
func (p *plan) versionQuad(member, v string) bool {
	if len(p.versions) == 0 || strings.HasSuffix(member, "Version") {
		return false
	}
	return slices.ContainsFunc(dotted.FindAllString(v, -1), func(tok string) bool {
		return strings.Count(tok, ".") == 3 && p.versions[tok]
	})
}

func colons(bare string) string {
	var b strings.Builder
	for i := 0; i+1 < len(bare); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(bare[i : i+2])
	}
	return b.String()
}

func constant(r string) func(string) string { return func(string) string { return r } }

// styled writes r in the case a found text is written in: all lower or all upper case follows it, anything else
// takes r as drawn.
func styled(value, r string) func(string) string {
	return func(found string) string {
		low, up := strings.ToLower(found), strings.ToUpper(found)
		switch {
		case found == value:
			return r
		case found == low && found != up:
			return strings.ToLower(r)
		case found == up && found != low:
			return strings.ToUpper(r)
		}
		return r
	}
}

// respell is styled for a GUID r, but that the 0x of a found GUID says nothing of its case. A text that is none, whose
// pseudonym came to look like one, has not the digits to write r by.
func respell(value, r string) func(string) string {
	digits, other := identity.Digits(r), styled(value, r)
	return func(found string) string {
		if found == value || guidIn(found) == "" {
			return other(found)
		}
		return identity.WriteAs(found, digits)
	}
}

// hexCase writes up where the digits found are in upper case, and lo elsewhere.
func hexCase(lo, up string) func(string) string {
	return func(found string) string {
		if found != strings.ToLower(found) && found == strings.ToUpper(found) {
			return up
		}
		return lo
	}
}

func (p *plan) prints(oldHex, newHex string) {
	for _, form := range [][2]string{{oldHex, newHex}, {colons(oldHex), colons(newHex)}} {
		p.sw.add(form[0], pattern{repl: hexCase(form[1], strings.ToUpper(form[1])), class: string(identity.Cert)})
	}
}

func sums(b []byte) [][]byte {
	a, c, d, e := sha1.Sum(b), sha256.Sum256(b), sha512.Sum384(b), sha512.Sum512(b)
	return [][]byte{a[:], c[:], d[:], e[:]}
}

func (p *plan) cert(oldPEM, newPEM, leaf string) {
	ob, _ := pem.Decode([]byte(oldPEM))
	nb, _ := pem.Decode([]byte(newPEM))
	if ob == nil || nb == nil {
		return
	}
	p.sw.add(oldPEM, pattern{repl: constant(newPEM), class: string(identity.Cert)})
	o, n := sums(ob.Bytes), sums(nb.Bytes)
	p.regenerated[hex.EncodeToString(n[1])] = true
	for i := range o {
		p.prints(hex.EncodeToString(o[i]), hex.EncodeToString(n[i]))
	}
	if hex.EncodeToString(o[1]) == leaf {
		p.leaf = hex.EncodeToString(n[1])
		if c, err := x509.ParseCertificate(nb.Bytes); err == nil {
			p.subject, p.issuer = c.Subject.String(), c.Issuer.String()
		}
	}
}

func v6Forms(a netip.Addr) []string {
	b := a.As16()
	var padded, short []string
	for i := 0; i < 16; i += 2 {
		w := binary.BigEndian.Uint16(b[i : i+2])
		padded, short = append(padded, fmt.Sprintf("%04x", w)), append(short, fmt.Sprintf("%x", w))
	}
	return []string{a.String(), strings.Join(padded, ":"), strings.Join(short, ":")}
}

type hexForm struct {
	class identity.Class
	pair  [2]string
}

// parents is each parent domain of a name of two or more labels, the longest first, never a top-level domain and
// never one of dots alone.
func parents(name string) []string {
	var out []string
	for rest := name; ; {
		_, r, ok := strings.Cut(rest, ".")
		if !ok || !strings.Contains(r, ".") || strings.Trim(r, ".") == "" {
			return out
		}
		out = append(out, r)
		rest = r
	}
}

// nameParts registers the parts of a name with pseudonyms consistent with its own, r: its first label, each parent
// domain, and an e-mail's local part and domain off the public namespaces; a part that is a word or too short to
// draw is none. domains holds each parent domain's pseudonym. A URL has no parts of its own: its host is an original too.
func (p *plan) nameParts(v identity.Original, r string, domains map[string]string, skip func(string) bool,
	word func(string) bool) {
	add := func(part, pseudo string) {
		switch {
		case part == "" || pseudo == "" || skip(part) || rules.PublicHost(part):
		case word(part):
			p.wordParts[v] = true
		default:
			p.sw.add(part, pattern{repl: styled(part, pseudo), class: string(identity.Name)})
		}
	}
	if isURL(v.Value) {
		return
	}
	value, r := strings.TrimSuffix(v.Value, "."), strings.TrimSuffix(r, ".")
	var dom string
	switch local, d, mail := strings.Cut(value, "@"); {
	case mail && local != "":
		if rules.PublicNamespace(d) {
			return
		}
		rl, rd, _ := strings.Cut(r, "@")
		add(local, rl)
		add(d, rd)
		dom = d
	case v.Domain:
		dom = value
	default:
		label, rest, ok := strings.Cut(value, ".")
		if !ok {
			return
		}
		rl, rrest, _ := strings.Cut(r, ".")
		add(label, rl)
		if strings.Contains(rest, ".") {
			add(rest, rrest)
		}
		dom = rest
	}
	for _, d := range parents(dom) {
		add(d, domains[strings.ToLower(d)])
	}
}

// sweepForm is how the sweep finds a class's originals in text. The zero form is unused: every class is listed.
type sweepForm int

const (
	_            sweepForm = iota
	sweepText              // as written, with its aliases, in the case it was found in
	sweepSession           // as sweepText, but never as a word of the capture
	sweepName              // as sweepText, and the parts of the name, which are drawn to match its own
	sweepHex               // each notation of its digits
	sweepAddress           // as written, and an IPv4 address with its padded forms
	sweepSecret            // each notation, but the percent-encoded, which the sweep's unescaping reads
	sweepTime              // by the times that a shift moves, in whatever form
	sweepCert              // by the plan's own certificate rules
	sweepNone              // nowhere: the value stands in other values
)

// sweeps is the form of every class; a test holds it to identity.Classes.
var sweeps = map[identity.Class]sweepForm{
	identity.Serial: sweepText, identity.UUID: sweepHex, identity.MAC: sweepHex, identity.IP: sweepAddress,
	identity.Name: sweepName, identity.Account: sweepText, identity.Cert: sweepCert, identity.Freetext: sweepNone,
	identity.Timestamp: sweepTime, identity.Session: sweepSession, identity.Secret: sweepSecret,
}

// draft is what a plan is built from.
type draft struct {
	key  []byte
	opts identity.Options
	// leaf is the TLS leaf's hash as recorded, lower case, or empty.
	leaf string
	set  *rules.Set
	// list is the originals collected, aliases the written forms of those held as read, and classedBy the rules that
	// classed each secret.
	list      []identity.Original
	aliases   map[identity.Original][]string
	classedBy map[identity.Original][]rules.Origin
	members   names // the capture's member names
	times     *moments
	room      int // the bytes the collected-bytes cap has left, which the parts of names and the spellings of GUIDs take from
}

// buildPlan draws every pseudonym and builds the sweep.
func buildPlan(d draft) (*plan, error) {
	values, err := d.values()
	if err != nil {
		return nil, err
	}
	// Last, so that no other pseudonym moves for them.
	made := madeGUIDs(d.list)
	drawn, err := identity.Pseudonyms(d.key, append(drawnFor(values), made...), d.opts)
	if err != nil {
		return nil, err
	}
	drawn, own := drawn[:len(values)], drawn[len(values):]
	p := d.plan(drawn[:len(d.list)])
	p.guids = guidsOf(drawn)
	if err := p.register(d, values, drawn); err != nil {
		return nil, err
	}
	p.sw.addMade(made, own)
	p.sw.addTimes(d.times)
	p.sw.build()
	return p, nil
}

func isURL(name string) bool { return strings.Contains(name, "://") }

// drawnFor is values as they are drawn: a name that is a URL draws what its host does, so a host has one pseudonym.
func drawnFor(values []identity.Original) []identity.Original {
	out := slices.Clone(values)
	for i, v := range out {
		if v.Class != identity.Name || v.Image || !isURL(v.Value) {
			continue
		}
		if h, ok := hostOriginal(rules.Host(v.Value)); ok && h.Class == identity.Name {
			out[i].Value = h.Value
		}
	}
	return out
}

// values are the originals to draw for: the list, then the other spellings of its addresses, digits and GUIDs and the parent
// domains of its names, each drawn to match.
func (d draft) values() ([]identity.Original, error) {
	values, room := slices.Clone(d.list), d.room
	seen := map[identity.Original]bool{}
	for _, v := range d.list {
		seen[identity.Original{Class: v.Class, Value: v.Value, Domain: v.Domain}] = true
	}
	aux := func(v identity.Original) {
		if !seen[v] {
			seen[v] = true
			values = append(values, v)
		}
	}
	for _, v := range d.list {
		switch sweeps[v.Class] {
		case sweepText:
			if d.isWord(v) {
				continue
			}
			for _, o := range respelled(v) {
				if room -= len(o.Value); room < 0 {
					return nil, errTooMany
				}
				aux(o)
			}
		case sweepHex:
			if forms, err := identity.Notations(v.Class, v.Value); err == nil {
				for _, f := range forms {
					aux(identity.Original{Class: v.Class, Value: f})
				}
			}
		case sweepAddress:
			text, _, _ := strings.Cut(v.Value, "/")
			if a, err := netip.ParseAddr(text); err == nil && a.Zone() == "" && !a.Is4In6() {
				if a.Is6() {
					for _, f := range v6Forms(a) {
						aux(identity.Original{Class: identity.IP, Value: f})
					}
				} else {
					aux(identity.Original{Class: identity.IP, Value: text})
				}
			}
		case sweepName:
			if isURL(v.Value) {
				continue
			}
			value := strings.ToLower(strings.TrimSuffix(v.Value, "."))
			if _, domain, ok := strings.Cut(value, "@"); ok {
				value = "x." + domain
			} else if v.Domain {
				value = "x." + value
			}
			if room -= len(value); room < 0 {
				return nil, errTooMany
			}
			for _, parent := range parents(value) {
				if room -= len(parent); room < 0 {
					return nil, errTooMany
				}
				aux(identity.Original{Class: identity.Name, Value: parent, Domain: true})
			}
		}
	}
	return values, nil
}

// plan is the plan of the pseudonyms drawn for the list, its sweep still empty.
func (d draft) plan(drawn []string) *plan {
	p := &plan{regenerated: map[string]bool{}, words: map[identity.Original]string{}, wordParts: map[identity.Original]bool{},
		unshifted: map[identity.Original]bool{}, numbers: map[string]bool{}, tokens: map[string]bool{}, set: d.set, drawn: drawn,
		shift: d.opts.TimeShift}
	p.sw = &sweeper{names: d.members, words: p.words}
	if d.members.vendor != nil {
		named := map[string]bool{}
		for _, v := range d.list {
			if v.Class == identity.Name && !v.Shaped {
				named[strings.ToLower(v.Value)] = true
			}
		}
		p.vendor = func(low string) bool { return named[low] && d.members.vendor(low) }
	}
	return p
}

func (d draft) isWord(v identity.Original) bool { return d.members.word != nil && d.members.word(v) }

// register gives the sweep each value with its pseudonym in drawn. Of two registrations of one text the first stands, so
// the order is a rule: certificates, numbers, the values as collected, digits, then the parts of names.
func (p *plan) register(d draft, values []identity.Original, drawn []string) error {
	for i, v := range values {
		if sweeps[v.Class] == sweepCert {
			p.cert(v.Value, drawn[i], d.leaf)
		}
	}
	if d.leaf != "" && p.leaf == "" {
		p.leaf = hmacHex(d.key, d.leaf)
		p.prints(d.leaf, p.leaf)
	}
	// A number's pseudonym is a number, so where a string original equals one, the number's is registered first.
	for i, v := range values {
		if !v.Number && number.MatchString(v.Value) && (i >= len(d.list) || !d.isWord(v)) {
			p.tokens[v.Value] = true
		}
		if v.Number && drawn[i] != v.Value && sweeps[v.Class] != sweepTime {
			p.numbers[v.Value] = true
			p.sw.add(v.Value, pattern{repl: constant(drawn[i]), class: string(v.Class)})
		}
	}
	written := func(v identity.Original, r string) {
		repl := styled
		if guidIn(r) != "" {
			repl = respell
		}
		for _, f := range slices.Concat([]string{v.Value}, d.aliases[v]) {
			p.sw.add(f, pattern{repl: repl(f, r), class: string(v.Class)})
		}
	}
	var digits hexForms
	for i, v := range values {
		r, listed := drawn[i], i < len(d.list)
		switch sweeps[v.Class] {
		case sweepText, sweepSession:
			if sweeps[v.Class] == sweepText && listed && d.isWord(v) {
				p.words[v] = r
			} else if !v.Number {
				written(v, r)
			}
		case sweepName:
			// A parent domain drawn for a name's parts is registered with them, by the name.
			switch {
			case !listed:
			case d.isWord(v):
				p.words[v] = r
			default:
				written(v, r)
			}
		case sweepHex:
			digits.note(v, r)
		case sweepAddress:
			p.address(v, r)
		case sweepSecret:
			p.secret(v, r, d.isWord(v), d.classedBy[v])
		case sweepTime:
			if _, ok := instant.Shift(v.Value, d.opts.TimeShift); !ok {
				p.unshifted[v] = true
			}
			if err := d.times.note(v.Value); err != nil {
				return err
			}
		}
	}
	digits.register(p.sw)
	domains := map[string]string{}
	for i, v := range values {
		if v.Class == identity.Name && v.Domain {
			domains[strings.ToLower(v.Value)] = drawn[i]
		}
	}
	for i, v := range d.list {
		if sweeps[v.Class] == sweepName {
			p.nameParts(v, drawn[i], domains, func(s string) bool { return d.set.Skip(identity.Name, s) },
				func(s string) bool { return d.isWord(identity.Original{Class: identity.Name, Value: s}) })
		}
	}
	return nil
}

func (p *plan) address(v identity.Original, r string) {
	kind := 4
	if strings.Contains(v.Value, ":") {
		kind = 6
	}
	p.sw.add(v.Value, pattern{repl: constant(r), ip: kind, class: string(v.Class)})
	if kind == 4 {
		for _, f := range paddedForms(v.Value) {
			p.sw.add(f, pattern{repl: padded(r), ip: kind, class: string(v.Class)})
		}
	}
}

// secret registers a secret, which the rules by classed; word says it is an ordinary word too.
func (p *plan) secret(v identity.Original, r string, word bool, by []rules.Origin) {
	if word {
		p.words[v] = r
	}
	// The percent-encoded form is left to the sweep's unescaping, which reads every class so. A value too long to take
	// its class is swept as written alone, so its matcher stays the size of the value.
	forms := []string{v.Value}
	if len(v.Value) <= rules.MaxValue {
		all, err := identity.Notations(identity.Secret, v.Value)
		if err != nil {
			// A value that is no valid text is written only as its bytes or as their base64.
			forms = append(forms, base64.StdEncoding.EncodeToString([]byte(v.Value)))
		} else {
			// A form writes a space as a plus, which unescaping leaves.
			read := func(f string) bool { return f != v.Value && decoded(f) == v.Value }
			forms = append(slices.DeleteFunc(all, read), strings.ReplaceAll(v.Value, " ", "+"))
		}
	}
	for k, f := range forms {
		if !slices.Contains(forms[:k], f) {
			// Only the word as written is one; its other notations are never words.
			p.sw.add(f, pattern{repl: constant(r), class: string(v.Class), whole: word && k == 0, by: by})
		}
	}
}

// hexForms are the values swept by their digits, in the order first noted, each with its pseudonym in lower and in
// upper case.
type hexForms struct {
	order []string
	forms map[string]*hexForm
}

func (h *hexForms) note(v identity.Original, r string) {
	k := string(v.Class) + strings.ToLower(v.Value)
	if h.forms[k] == nil {
		if h.forms == nil {
			h.forms = map[string]*hexForm{}
		}
		h.forms[k] = &hexForm{class: v.Class}
		h.order = append(h.order, k)
	}
	if strings.ContainsAny(v.Value, "ABCDEF") && !strings.ContainsAny(v.Value, "abcdef") {
		h.forms[k].pair[1] = r
	} else {
		h.forms[k].pair[0] = r
	}
}

func (h *hexForms) register(sw *sweeper) {
	for _, k := range h.order {
		f := h.forms[k]
		lo, up := f.pair[0], f.pair[1]
		if lo == "" {
			lo = strings.ToLower(up)
		}
		if up == "" {
			up = strings.ToUpper(lo)
		}
		text := k[len(f.class):]
		sw.add(text, pattern{class: string(f.class), repl: hexCase(lo, up)})
		if f.class == identity.MAC && len(text) == 12 {
			sw.add(scan.KernelName+text, pattern{class: string(f.class), repl: constant(scan.KernelName + lo)})
		}
	}
}

func hmacHex(key []byte, leaf string) string {
	h := hmac.New(sha256.New, key)
	h.Write(identity.Message("leaf", leaf))
	return hex.EncodeToString(h.Sum(nil))
}

// paddedForms are the other ways a dotted quad, and any prefix length after it, is written with zeros before the
// octets of fewer than three digits.
func paddedForms(value string) []string {
	quad, length, prefixed := strings.Cut(value, "/")
	parts := strings.Split(quad, ".")
	if len(parts) != 4 || slices.ContainsFunc(parts, func(o string) bool { return o == "" || len(o) > 3 }) {
		return nil
	}
	forms := []string{""}
	for _, o := range parts {
		var next []string
		for _, f := range forms {
			for w := len(o); w <= 3; w++ {
				next = append(next, f+"."+strings.Repeat("0", w-len(o))+o)
			}
		}
		forms = next
	}
	for i := range forms {
		forms[i] = forms[i][1:]
		if prefixed {
			forms[i] += "/" + length
		}
	}
	return forms[1:]
}

// padded is r with every octet of three digits, the form of an address written with zeros before its octets; a
// prefix length after it is kept.
func padded(r string) func(string) string {
	return func(found string) string {
		quad, _, _ := strings.Cut(found, "/")
		zeros := false
		for _, o := range strings.Split(quad, ".") {
			zeros = zeros || len(o) > 1 && o[0] == '0'
		}
		addr, length, prefixed := strings.Cut(r, "/")
		parts := strings.Split(addr, ".")
		if !zeros || len(parts) != 4 {
			return r
		}
		for i, o := range parts {
			parts[i] = strings.Repeat("0", max(0, 3-len(o))) + o
		}
		if prefixed {
			return strings.Join(parts, ".") + "/" + length
		}
		return strings.Join(parts, ".")
	}
}
