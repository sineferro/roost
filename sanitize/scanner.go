// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/libhootl/redact/texturl"
	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

const (
	maxFindings = 1 << 20
	// window is the bytes on each side of its match whose shape a finding shows.
	window = 32
	hidden = "<match>"
)

var (
	errTooFindings = errors.New("sanitize: too many residual findings")
	etagNames      = map[string]bool{"etag": true, "if-match": true, "if-none-match": true}
	linkFields     = map[string]bool{"url": true, "from": true, "raw": true, "key": true, "pointer": true, "target": true}
	pathNames      = map[string]bool{"location": true, "link": true, "content-location": true}
)

// i32 is n as an int32: the caps on what is collected and read keep every offset and count far inside it.
func i32(n int) int32 {
	if n < math.MinInt32 || n > math.MaxInt32 {
		panic("sanitize: past the range of an offset")
	}
	return int32(n)
}

// foldRune is r's case fold: the least rune of its Unicode fold orbit.
func foldRune(r rune) rune {
	least := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		least = min(least, f)
	}
	return least
}

// fold is s with each rune case folded, with for each of its bytes the offset in s of the rune it came from,
// and one more for the end; off is nil when every byte stayed where it was.
func fold(s string) (out string, off []int32) {
	b := make([]byte, 0, len(s))
	for i, r := range s {
		n := len(b) // RuneLen does not say what is appended for a byte that is not UTF-8
		f, size := r, utf8.RuneLen(r)
		if r == utf8.RuneError && !strings.HasPrefix(s[i:], string(utf8.RuneError)) {
			b, size = append(b, s[i]), 1
		} else {
			f = foldRune(r)
			b = utf8.AppendRune(b, f)
		}
		if off == nil && (utf8.RuneLen(f) != size || len(b) != i+size) {
			off = slices.Grow(off, len(s)+1)
			for k := range n {
				off = append(off, i32(k))
			}
		}
		if off != nil {
			for len(off) < len(b) {
				off = append(off, i32(i))
			}
		}
	}
	if off == nil {
		return string(b), nil
	}
	return string(b), append(off, i32(len(s)))
}

// pseudonymous says whether a certificate holds only what the sanitizer writes into one: an Ed25519 key and every
// subject and issuer value and alternative name in pseudonym form.
func pseudonymous(c *x509.Certificate) bool {
	if _, ok := c.PublicKey.(ed25519.PublicKey); !ok {
		return false
	}
	for _, n := range append(slices.Clone(c.Subject.Names), c.Issuer.Names...) {
		v, ok := n.Value.(string)
		if !ok || len(v) > 2 && !identity.Name.Drawn(v) {
			return false
		}
	}
	for _, n := range c.DNSNames {
		if !identity.Name.Drawn(n) {
			return false
		}
	}
	for _, ip := range c.IPAddresses {
		if a, ok := netip.AddrFromSlice(ip); !ok || !identity.DrawnAddr(a.Unmap()) && !identity.Kept(a.Unmap()) {
			return false
		}
	}
	return true
}

func (s *scanner) regenerated(c *x509.Certificate) bool {
	if s.opts.regenerated != nil {
		sum := sha256.Sum256(c.Raw)
		return s.opts.regenerated[hex.EncodeToString(sum[:])]
	}
	sum := sha256.Sum256(c.Raw)
	return pseudonymous(c) || s.opts.given.is(hex.EncodeToString(sum[:]))
}

// eachCertificate calls f with each PEM certificate in s and the span between its own BEGIN line and its END line:
// text after an earlier BEGIN with no END of its own, which a broken block leaves, lies outside it.
func eachCertificate(s string, f func(span [2]int, c *x509.Certificate)) {
	const begin, end = "-----BEGIN CERTIFICATE-----", "-----END CERTIFICATE-----"
	for at := 0; ; {
		i := strings.Index(s[at:], begin)
		if i < 0 {
			return
		}
		i += at
		j := strings.Index(s[i+len(begin):], end)
		if j < 0 {
			return
		}
		e := i + len(begin) + j
		i += strings.LastIndex(s[i:e], begin)
		at = e + len(end)
		block, _ := pem.Decode([]byte(s[i:at]))
		if block == nil {
			continue
		}
		if c, err := x509.ParseCertificate(block.Bytes); err == nil {
			f([2]int{i + len(begin), e}, c)
		}
	}
}

// within says whether [i, j) lies wholly inside one of spans, which are sorted and apart.
func within(spans [][2]int, i, j int) bool {
	k, _ := slices.BinarySearchFunc(spans, i, func(sp [2]int, at int) int { return sp[1] - at - 1 })
	return k < len(spans) && spans[k][0] <= i && j <= spans[k][1]
}

func (s *scanner) collectPrints(text string) {
	eachCertificate(text, func(_ [2]int, c *x509.Certificate) {
		if s.regenerated(c) {
			for _, d := range sums(c.Raw) {
				s.prints[hex.EncodeToString(d)] = true
			}
		}
	})
}

type finding struct {
	File    string `json:"file"`
	Pointer string `json:"pointer"`
	Offset  int    `json:"offset"`
	Matcher string `json:"matcher"`
	Kind    string `json:"kind"`
	SHA256  string `json:"sha256"`
	Context string `json:"context"`
	Length  int    `json:"length,omitzero"` // of what may be a login, in bytes
	URL     string `json:"url,omitzero"`    // the mark of that
	Waived  bool   `json:"waived"`
}

type reviewEntry struct {
	File    string `json:"file"`
	Pointer string `json:"pointer"`
	Count   int    `json:"count,omitzero"` // of the places it stands for, where they are of times and more than one
}

// The kinds of finding, and what a kept finding's matcher starts with before its class.
const (
	kindScan   = "scan"
	kindKept   = "kept"
	kindNotice = "notice"
	// kindUnproved is an address in the form of a pseudonym that a scan with no list of them cannot tell from an original. No
	// report holds one, as a run knows its own.
	kindUnproved = "unproved"
	// kindUnlisted is one in a verbatim document, which counts as a finding: no rule reads it, so an original there is likely.
	kindUnlisted = "unlisted"
	keptPrefix   = "kept-"
)

// printedKept says whether a run's end prints its kept findings of each class; a test holds it to identity.Classes.
var printedKept = map[identity.Class]bool{
	identity.Serial: true, identity.UUID: true, identity.MAC: true, identity.IP: true, identity.Name: false,
	identity.Account: false, identity.Cert: false, identity.Freetext: false, identity.Timestamp: false,
	identity.Session: false, identity.Secret: false,
}

// scanResult is what the residual scan found in a tree: its findings, which of the run's waivers it used, by
// their place in the list, and the places listed for review.
type scanResult struct {
	findings []finding
	used     []bool
	review   []reviewEntry
	listed   bool // as the scanner's
}

// unused are the waivers no scan of the run used, a credential waiver's member name left out, as a report shows
// no name the vocabulary does not.
func unused(waivers []Waiver, used []bool) []Waiver {
	var out []Waiver
	for i, w := range waivers {
		if !used[i] {
			w.Name = ""
			out = append(out, w)
		}
	}
	return out
}

// binds says whether a waiver of a finding's place holds for the finding: a credential finding's waiver gives the
// member name and the length of the value it waives, so a value that comes to stand where a waived one stood, by
// the place a report shows, is not waived with it.
func binds(w Waiver, r rawFinding) bool {
	switch r.matcher {
	case credMatcher:
		return w.Name == r.name && w.Length == r.length
	case loginMatcher:
		return w.Length == r.length && (w.URL == "" || w.URL == r.mark)
	}
	return true
}

// scanOptions are what sanitize knows that verify does not: the originals, which no finding may show, the
// certificates it wrote, the only ones it exempts, and the originals the output keeps and the places of its words. Both
// know the lists.
type scanOptions struct {
	deny    []string
	waivers []Waiver
	// originals are the spans of a text where an original stands, whether the sweep would take it there or not.
	originals func(t string) [][2]int
	// coded are the secrets that a text holds in a coding, found by decoding it.
	coded       func(t string) []leftover
	regenerated map[string]bool
	kept        []keptText
	words       []placeRef
	times       []dated
	// most is the most bytes of one body read.
	most int64
	// live are the shapes sanitize's input holds outside its registries and schemas, and every notation of each
	// original collected, so its prose guard is stricter than verify's, which reads only the output.
	live map[string]bool
	// opaque and pages are the body files sanitize wrote coded as read, and the small error pages, as the input
	// decided them. The output's reading decides as verify's does, and where the input decided otherwise the
	// input's notice is given too.
	opaque, pages map[string]bool
	// stamping are the rule files that the stamp will name which a clean scan gets the output; nil in verify, which reads it.
	stamping []rules.Info
	// macs are the digits of the MAC pseudonyms written, as their form is one an original may have; nil when they are not known.
	macs map[string]bool
	// guids are those of the GUID pseudonyms, which have no form at all.
	guids map[string]bool
	// products are the texts of the SKUs that a run kept, as productText gives them.
	products map[string]bool
	// passed gathers what no rule knows for a run's report, nil in verify.
	passed *passing
	// creds are the rules a trace's bodies are read by for credentials alone: what they rule is no finding of a
	// credential, though none of them exempts anything else.
	creds *rules.Set
	// logins are the texts that a waiver says are no logins, and doubts the places of those that the sweep read as ones that
	// may be.
	logins *logins
	doubts []doubted
	// given are the values that a fill gave.
	given filledValues
}

// rawFinding is a finding before its place is told from its siblings: its pointer shown, and as written.
type rawFinding struct {
	file, written  string
	shown          []string
	offset, length int // the match's bytes as read
	matcher, kind  string
	context        string
	name           string // the member a credential finding's value is under, which only its waiver gives
	mark           string // of what may be a login, by which a waiver says that it is none
}

type rawKey struct {
	file, written string
	offset        int
	matcher, kind string
}

type scanner struct {
	guards *guards
	budget *budget
	opts   scanOptions
	vocab  *dmtf.Names
	props  *dmtf.Names
	deny   *textset.Set
	prints map[string]bool
	// live are the shapes the output holds outside its registries and schemas, by shapeKey.
	live       map[string]bool
	oem        map[string]bool // the tree's OEM namespace names
	raw        []rawFinding
	seen       map[rawKey]bool
	review     []reviewEntry
	listed     bool // whether the output holds a pseudonym that only the list of those of GUIDs tells from an original
	*attrIndex      // of the capture, or of the trace
}

// visible is a member name as a displayed pointer shows it: only a name the shipped vocabulary lists whole, actions
// and annotations included; anything else is hidden.
func (s *scanner) visible(name string) string {
	if s.vocab.Has(name) {
		return name
	}
	return hidden
}

// show is the segments of a pointer as the report shows them. In a body a segment is shown if it is an array's
// index or a name the vocabulary allows; the other files' field names are the formats', but for the keys of the
// capture's host state.
func (s *scanner) show(file string, path []string, index []bool) []string {
	out := make([]string, len(path))
	body := strings.HasPrefix(file, "bodies/") || strings.Contains(file, "/bodies/")
	for i, seg := range path {
		switch {
		case body && i < len(index) && index[i]:
			out[i] = seg
		case body:
			out[i] = s.visible(seg)
		case file == "capture.json" && i >= 2 && path[0] == "hostState":
			out[i] = hidden
		default:
			out[i] = seg
		}
	}
	return out
}

// add records a finding of length bytes at a place, its context shown. A place seen again is not recorded again.
func (s *scanner) add(file string, path []string, index []bool, offset, length int, matcher, kind, context string) error {
	key := rawKey{file, pointerOf(path), offset, matcher, kind}
	if s.seen[key] {
		return nil
	}
	if len(s.raw) >= maxFindings {
		return errTooFindings
	}
	s.seen[key] = true
	s.raw = append(s.raw, rawFinding{file: file, written: key.written, shown: s.show(file, path, index),
		offset: offset, length: length, matcher: matcher, kind: kind, context: context})
	return nil
}

// notice records a notice of a whole file.
func (s *scanner) notice(file, matcher, context string) error {
	return s.add(file, nil, nil, 0, 0, matcher, kindNotice, context)
}

// coded gives the notices of a body's coding: encoded when it was left coded, or the input's reading of it was,
// since what the input left coded was not swept whatever the output's reading. It says whether the body stays
// unread.
func (s *scanner) coded(file string, ob opened, leftCoded bool) (bool, error) {
	if ob.opaque || leftCoded {
		if err := s.notice(file, "encoded", "the body is encoded: left as it was"); err != nil || ob.opaque {
			return ob.opaque, err
		}
	}
	return false, nil
}

// ordinal is segs with n added to its last hidden segment, if one is hidden.
func ordinal(segs []string, n int) []string {
	for j := len(segs) - 1; j >= 0; j-- {
		if segs[j] == hidden {
			segs = slices.Clone(segs)
			segs[j] = hidden + "#" + strconv.Itoa(n)
			return segs
		}
	}
	return segs
}

// twin says whether a scan matcher finds the shape of a kept original's class.
func twin(kept, scanned string) bool {
	c, err := identity.Parse(strings.TrimPrefix(kept, keptPrefix))
	return err == nil && facts.Shadows(c, scanned)
}

// result is the findings with their places told apart and the waivers applied: a place shown the same as others
// of its offset, matcher and kind takes an ordinal on its last hidden segment, and each waiver waives one finding
// at most, the first of its place. A kept finding's matcher names it kept, so no scan waiver waives it. A scan
// finding of the very text of a kept one, its twin, is the kept one's alone, unless nothing else is shown; as
// verify reports the twin alone, a kept finding's waiver waives a twin no waiver of its own waives. It says which
// waivers it used.
func (s *scanner) result(waivers []Waiver) ([]finding, []bool) {
	keyOf := func(i int) rawKey {
		r := s.raw[i]
		return rawKey{r.file, pointerOf(r.shown), r.offset, r.matcher, r.kind}
	}
	// Ordinals are told over every finding, twins included, as verify, which keeps them, tells them.
	total, told := map[rawKey]int{}, map[rawKey]int{}
	for i := range s.raw {
		total[keyOf(i)]++
	}
	pointers := make([]string, len(s.raw))
	for i, r := range s.raw {
		k, shown := keyOf(i), r.shown
		told[k]++
		if total[k] > 1 {
			shown = ordinal(shown, told[k])
		}
		pointers[i] = pointerOf(shown)
	}
	type extent struct {
		file, written  string
		offset, length int
	}
	kept := map[extent][]int{}
	for i, r := range s.raw {
		if r.kind == kindKept {
			e := extent{r.file, r.written, r.offset, r.length}
			kept[e] = append(kept[e], i)
		}
	}
	// A twin is dropped, and the kept finding takes its place as shown, which the kept one's waiver then names.
	dropped := make([]bool, len(s.raw))
	paired := map[int]bool{}
	for i, r := range s.raw {
		if r.kind != kindScan || r.context == hidden {
			continue
		}
		for _, k := range kept[extent{r.file, r.written, r.offset, r.length}] {
			if !paired[k] && twin(s.raw[k].matcher, r.matcher) {
				paired[k], dropped[i], pointers[k] = true, true, pointers[i]
				break
			}
		}
	}
	waived := map[Waiver][]int{}
	for i, w := range waivers {
		k := Waiver{File: w.File, Pointer: w.Pointer, Offset: w.Offset, Matcher: w.Matcher}
		waived[k] = append(waived[k], i)
	}
	used := make([]bool, len(waivers))
	var out []finding
	for i, r := range s.raw {
		if dropped[i] {
			continue
		}
		f := finding{File: r.file, Pointer: pointers[i], Offset: r.offset, Matcher: r.matcher, Kind: r.kind,
			Context: r.context, URL: r.mark}
		if r.matcher == loginMatcher {
			f.Length = r.length
		}
		k := Waiver{File: f.File, Pointer: f.Pointer, Offset: f.Offset, Matcher: f.Matcher}
		f.SHA256 = placeSum(k, r.kind)
		for _, n := range waived[k] {
			if !used[n] && binds(waivers[n], r) {
				used[n], f.Waived = true, true
				break
			}
		}
		out = append(out, f)
	}
	settleLogins(out, waivers, used)
	for i := range out {
		f := &out[i]
		if f.Waived || f.Kind != kindScan {
			continue
		}
		for n, w := range waivers {
			if !used[n] && w.File == f.File && w.Pointer == f.Pointer && w.Offset == f.Offset && twin(w.Matcher, f.Matcher) {
				used[n], f.Waived = true, true
				break
			}
		}
	}
	return out, used
}

// settleLogins waives each finding of a text that may be a login once one of the same text is waived, or a waiver says that it is
// none.
func settleLogins(fs []finding, waivers []Waiver, used []bool) {
	settled, length := map[string]bool{}, map[string]int{}
	for _, f := range fs {
		settled[f.URL], length[f.URL] = settled[f.URL] || f.Waived, f.Length
	}
	for i, w := range waivers {
		if w.URL != "" && length[w.URL] == w.Length {
			settled[w.URL], used[i] = true, true
		}
	}
	for i := range fs {
		if f := &fs[i]; f.URL != "" {
			f.Waived = settled[f.URL]
		}
	}
}

// hiddenSpans are the spans of t a finding's context shows as <match>: every shape the scan knows there, exempt or not,
// every run of hex digits that could be part of an identifier, every URL credential and query value, the hits,
// and, in sanitize, each original wherever it stands; sorted and merged.
func (s *scanner) hiddenSpans(t string, path bool, hits []scan.Found) [][2]int {
	spans := s.opts.logins.shapeSpans(t, path)
	for _, m := range hits {
		spans = append(spans, [2]int{m.At, m.At + len(m.Text)})
	}
	for _, m := range longHex.FindAllStringIndex(t, -1) {
		spans = append(spans, [2]int{m[0], m[1]})
	}
	if s.opts.originals != nil {
		spans = append(spans, s.opts.originals(t)...)
	}
	return merged(spans)
}

// urlSecrets are the spans in t of the credentials and query values of its URLs.
func (l *logins) urlSecrets(t string) [][2]int {
	var spans [][2]int
	for p := range l.urlParts(t) {
		if p.Kind != texturl.Host {
			spans = append(spans, [2]int{p.Start, p.End})
		}
	}
	return spans
}

// shapeSpans are the spans in t of every shape the scan knows, and of every URL credential and query value.
func (l *logins) shapeSpans(t string, path bool) [][2]int {
	spans := l.urlSecrets(t)
	for _, m := range scan.Text(t, path) {
		spans = append(spans, [2]int{m.At, m.At + len(m.Text)})
	}
	return spans
}

// longHex is a run of hex digits, joined by single separators, of twelve digits or more: any may be part of an
// identifier a window cuts.
var longHex = regexp.MustCompile(`[0-9A-Fa-f](?:[:.-]?[0-9A-Fa-f]){11,}`)

// merged is spans sorted, those that meet joined.
func merged(spans [][2]int) [][2]int {
	slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
	var out [][2]int
	for _, sp := range spans {
		if n := len(out); n > 0 && sp[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], sp[1])
			continue
		}
		out = append(out, sp)
	}
	return out
}

// maskWith is a name the report shows, a type, a URL or a pointer, with each match the scan makes in it, and
// each original where the sweep would take it, hidden.
func maskWith(originals func(string) [][2]int, t string) string {
	spans := append((*logins)(nil).shapeSpans(t, strings.HasPrefix(t, "/")), originals(t)...)
	return masked(t, merged(spans), 0, len(t), func(plain string) string { return plain })
}

// masked is t[from:to] with each hidden span in it shown as <match>, and what stands between them as show has it.
func masked(t string, spans [][2]int, from, to int, show func(string) string) string {
	var b strings.Builder
	k, _ := slices.BinarySearchFunc(spans, from, func(sp [2]int, at int) int { return sp[1] - at })
	at := from
	for ; k < len(spans) && spans[k][0] < to; k++ {
		if sp := spans[k]; sp[1] > at {
			b.WriteString(show(t[at:max(at, sp[0])]))
			b.WriteString(hidden)
			at = min(sp[1], to)
		}
	}
	if at < to {
		b.WriteString(show(t[at:to]))
	}
	return b.String()
}

// pseudonym says whether a text is a pseudonym of the class: of the digits of a MAC or a GUID, one that the run is known to have
// written, or one that begins as only a pseudonym of hex digits does.
func (s *scanner) pseudonym(c identity.Class, text string) bool {
	switch c {
	case identity.MAC:
		return s.opts.macs[text] || identity.Serial.Drawn(text)
	case identity.Serial:
		if !c.Drawn(text) && s.opts.guids[text] {
			s.listed = true
			return true
		}
	}
	return c.Drawn(text)
}

// unproved says whether a match is an address or a GUID that may be a pseudonym, where those written are not known.
func (s *scanner) unproved(m scan.Found) bool {
	return s.opts.macs == nil && m.Matcher == scan.MAC && identity.MAC.Drawn(m.Text) ||
		s.opts.guids == nil && m.Matcher == scan.Hex && len(hwid.Read(m.Text)) == hwid.GUIDDigits
}

// where is the place of a string: its file, the path in it, and which of the path's segments are indexes.
type where struct {
	file  string
	path  []string
	index []bool
}

// unclearLogins records what may be the login of a URL in t. A run hides each but those that a waiver says are none, so one
// stands only where nothing is replaced, such as in a member's name, or in what no run wrote.
func (s *scanner) unclearLogins(w where, t string) error {
	if !holdsURL(t) {
		return nil
	}
	for p := range s.opts.logins.urls(t) {
		if n := p.End - p.Start; p.Kind == texturl.Unclear {
			if err := s.add(w.file, w.path, w.index, p.Start, n, loginMatcher, kindScan, unclearNote(n)); err != nil {
				return err
			}
		}
	}
	return nil
}

// textOpts say how one string is read: whether shapes are looked for, whether it is a Redfish path, whether it is
// a registry or schema's text, and of its prose, and whether it is a member name of a body, which no pseudonym is written
// into, so that a shape in the form of one is an original. Unruled is a text of a verbatim document. Bare has a finding tell
// nothing of what stands beside it. Of says which shapes are looked for, nil for all.
type textOpts struct {
	shapes, path, registry, static, raw, unruled, bare bool
	of                                                 func(scan.Found) bool
}

// text scans one string for shapes, denylist words and what may be a URL's login.
func (s *scanner) text(w where, str string, o textOpts) error {
	if err := s.unclearLogins(w, str); err != nil {
		return err
	}
	views := []view{{str, nil}}
	if v := unescapedView(str); v.off != nil {
		views = append(views, v)
	}
	if s.opts.coded != nil {
		for _, l := range s.opts.coded(str) {
			s.opts.kept = append(s.opts.kept, keptText{placeRef: placeRef{w.file, slices.Clone(w.path), slices.Clone(w.index)},
				offset: l.at, length: len(l.text), class: string(l.class), checked: true})
		}
	}
	for _, v := range views {
		var hits []scan.Found
		if o.shapes {
			var regen [][2]int
			if strings.Contains(v.text, "-----BEGIN CERTIFICATE-----") {
				eachCertificate(v.text, func(span [2]int, c *x509.Certificate) {
					if s.regenerated(c) {
						regen = append(regen, span)
					}
				})
			}
			drawn := s.pseudonym
			if o.raw {
				drawn = func(identity.Class, string) bool { return false }
			}
			for _, m := range scan.Except(v.text, o.path, drawn) {
				switch {
				case o.of != nil && !o.of(m):
				case s.guards.skip(v.text, m), o.registry && versionQuad(v.text, m):
				// An example in a registry's prose is no identifier unless the output holds it elsewhere.
				case o.static && !s.live[shapeKey(m)]:
				case s.prints[hwid.Hex(m.Text)], s.opts.given.is(m.Text), s.opts.given.in(m.Text):
				case within(regen, m.At, m.At+len(m.Text)), m.Matcher == scan.Base64 && hiddenLogin(m.Text):
				default:
					hits = append(hits, m)
				}
			}
		}
		if s.deny != nil {
			folded, off := fold(v.text)
			s.deny.Each(folded, false, func(at, n, _ int) bool {
				i, j := at, at+n
				if off != nil {
					i, j = int(off[i]), int(off[j])
				}
				hits = append(hits, scan.Found{Match: scan.Match{At: i, Text: v.text[i:j]}, Matcher: "denylist"})
				return true
			})
		}
		if len(hits) == 0 {
			continue
		}
		spans := s.hiddenSpans(v.text, o.path, hits)
		for _, m := range hits {
			start, end := max(0, m.At-window), min(len(v.text), m.At+len(m.Text)+window)
			// Only the shape of the neighbours: a name, a serial or a word beside the match may be an original no scan knows.
			context := masked(v.text, spans, start, end, scan.Shape)
			if o.bare {
				context = hidden
			}
			kind := kindScan
			if !o.raw && s.unproved(m) {
				kind = kindUnproved
				if o.unruled {
					kind = kindUnlisted
				}
			}
			if err := s.add(w.file, w.path, w.index, v.at(m.At), len(m.Text), m.Matcher, kind, context); err != nil {
				return err
			}
		}
	}
	return nil
}

// hiddenLogin says whether run is base64 of nothing but a login whose secret was hidden, as a run writes it.
func hiddenLogin(run string) bool {
	text, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(run, "="))
	if err != nil {
		text, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(run, "="))
	}
	user, secret, ok := strings.Cut(string(text), ":")
	odd := func(r rune) bool { return r <= ' ' || r > '~' }
	return err == nil && ok && credential.Marked(secret) && !strings.ContainsFunc(user, odd)
}

// placeSum is the hash that names the finding of a kind at a place.
func placeSum(at Waiver, kind string) string {
	place := []string{at.File, at.Pointer, strconv.Itoa(at.Offset), at.Matcher, kind}
	sum := sha256.Sum256([]byte(strings.Join(place, "\x00")))
	return hex.EncodeToString(sum[:])
}
