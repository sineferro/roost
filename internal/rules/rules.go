// SPDX-License-Identifier: BSD-3-Clause

package rules

import (
	"errors"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/stamp"
)

var errRefused = errors.New("rules: not a JSON body")

// MaxValue is the most bytes of a classified value taken in its class; a longer one is a secret.
const MaxValue = 64 << 10

// Rule is one property rule.
type Rule struct {
	Property string
	Type     string
	Action   Action
	// Class is the identity class a replace rule draws its values in; it is empty for any other action.
	Class  string
	Prefix string
	Domain bool
	Suffix bool
	Image  bool
	// Members makes a keep rule cover only a string directly under one of them, each name exact, in the resource's
	// own member of exactly the rule's name.
	Members []string
	// whole makes a review rule cover what its property holds, but a secret's: only a key store's subjects and
	// issuers, whose names are a public certificate's.
	whole bool
}

// File is one rule file.
type File struct {
	Name       string
	Version    int
	Properties []Rule
	parts      []part
	// Placeholders are values no rule collects.
	Placeholders []string
	// CredentialHeaders are headers a vendor uses for credentials, beyond those every run redacts.
	CredentialHeaders []string
	sum               string
}

func (r Rule) identifier() bool { return r.Action == ActionReplace }

// CredentialHeaders are the credential headers the set's files add.
func (s *Set) CredentialHeaders() []string {
	var out []string
	for _, f := range s.files {
		out = append(out, f.CredentialHeaders...)
	}
	return out
}

// part collects the names a pattern finds inside a string of one member of one type of resource.
type part struct {
	typ, member string
	re          *regexp.Regexp
}

// Parts are the names the set's parts find in v, the string value of member of a resource of type typ: each part
// of that type, and of that member without regard to case where it names one, collects the group of every match of
// its pattern. Each is a name drawn in its own shape. A group that matched nothing, or no byte, collects nothing.
// A scan is linear in the string, and the pattern's instructions (maxProg, at load) bound its cost per byte; how many
// names a run collects is the collector's to cap.
func (s *Set) Parts(typ, member, v string) []identity.Original {
	var out []identity.Original
	for _, f := range s.files {
		for _, p := range f.parts {
			if p.typ != typ || p.member != "" && !strings.EqualFold(p.member, member) {
				continue
			}
			for _, m := range p.re.FindAllStringSubmatch(v, -1) {
				if m[1] != "" {
					out = append(out, identity.Original{Class: identity.Name, Value: m[1], Shaped: true})
				}
			}
		}
	}
	return out
}

type entry struct {
	Rule
	file, at int
	name     string // the property as the rule writes it
	kind     kind   // of a rule that a name's words make, which is of no file
}

// index is one file's rules by name.
type index struct {
	exact    map[string][]entry
	suffixes []entry
}

// Set is the rule files a run applies, base first.
type Set struct {
	files        []File
	idx          []index
	placeholders map[string]bool
	keys         func() *Set
	covered      []string
}

// Covered are the names of the files, sorted, with a rule that base also gives otherwise: base's applies, and the
// file's never takes effect. It is no refusal, so that a base which comes to rule more breaks no roost.
func (s *Set) Covered() []string { return s.covered }

// New is the set of files, applied in the order given. It refuses files whose rules cannot all take effect.
func New(files ...File) (*Set, error) {
	covered, err := check(files)
	if err != nil {
		return nil, err
	}
	s := build(files)
	s.covered = covered
	return s, nil
}

func build(files []File) *Set {
	s := &Set{files: files, idx: make([]index, len(files)), placeholders: map[string]bool{}}
	s.keys = sync.OnceValue(func() *Set {
		return s.reviewing([]string{"CertificateString", "SignatureString", "Subject", "Issuer"}, "Subject", "Issuer")
	})
	for i, f := range files {
		s.idx[i].exact = map[string][]entry{}
		for j, r := range f.Properties {
			e := entry{Rule: r, file: i, at: j, name: r.Property}
			e.Property = strings.ToLower(r.Property)
			if r.Suffix {
				s.idx[i].suffixes = append(s.idx[i].suffixes, e)
			} else {
				s.idx[i].exact[e.Property] = append(s.idx[i].exact[e.Property], e)
			}
		}
		for _, p := range f.Placeholders {
			s.placeholders[strings.ToLower(p)] = true
		}
	}
	return s
}

// For is the set the body at url takes, so every reader of a body classes it one way. A Secure Boot key store's
// bodies take a set built once, whose rules on certificates, their subjects and issuers, and signatures, public
// vendor keys, are made review rules, kept and listed; oem is the capture's OEM namespaces.
func (s *Set) For(url string, oem map[string]bool) *Set {
	if keyStore(url, oem) {
		return s.keys()
	}
	return s
}

// keyStore says whether a URL is in a Secure Boot key store: a path below a system's SecureBoot/SecureBootDatabases,
// or its SecureBoot/Oem/<vendor>/Certificates for a vendor among oem; each segment a name, its query and fragment
// aside.
func keyStore(url string, oem map[string]bool) bool {
	if i := strings.IndexAny(url, "?#"); i >= 0 {
		url = url[:i]
	}
	rest, ok := strings.CutPrefix(url, "/redfish/v1/Systems/")
	segs := strings.Split(rest, "/")
	if !ok || len(segs) < 3 || segs[1] != "SecureBoot" {
		return false
	}
	if segs[2] != "SecureBootDatabases" && (segs[2] != "Oem" || len(segs) < 5 || !oem[segs[3]] || segs[4] != "Certificates") {
		return false
	}
	for k, seg := range segs {
		if seg == "." || seg == ".." || seg == "" && k != len(segs)-1 {
			return false
		}
	}
	return true
}

// reviewing is the set with every rule on the named properties made a review rule, those on whole of them
// covering what they hold.
func (s *Set) reviewing(names []string, whole ...string) *Set {
	files := make([]File, len(s.files))
	for i, f := range s.files {
		f.Properties = slices.Clone(f.Properties)
		for j, r := range f.Properties {
			if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(r.Property, n) }) {
				f.Properties[j].Action, f.Properties[j].Class = ActionReview, ""
				f.Properties[j].whole = slices.ContainsFunc(whole, func(n string) bool {
					return strings.EqualFold(r.Property, n)
				})
			}
		}
		files[i] = f
	}
	return build(files)
}

// Info is a rule file's name, version and the digest of its bytes.
type Info = stamp.RuleFile

// Files lists the rule files in the set.
func (s *Set) Files() []Info {
	out := make([]Info, len(s.files))
	for i, f := range s.files {
		out[i] = Info{Name: f.Name, Version: f.Version, SHA256: f.sum}
	}
	return out
}

// better says whether a is chosen over b within one file: an identifier before any other rule, then the typed rule
// and the earlier.
func better(a, b *entry) bool {
	if ia, ib := a.identifier(), b.identifier(); ia != ib {
		return ia
	}
	if ta, tb := a.Type != "", b.Type != ""; ta != tb {
		return ta
	}
	return a.at < b.at
}

// lookup is the rule a whole name takes in the file, nil for none: an exact rule, else a suffix rule, which a name with trailing
// digits takes as well as one without.
func (x *index) lookup(name, typ string, suffixes bool) *entry {
	var best *entry
	exact := x.exact[name]
	for i := range exact {
		if e := &exact[i]; (e.Type == "" || e.Type == typ) && (best == nil || better(e, best)) {
			best = e
		}
	}
	if best != nil || !suffixes {
		return best
	}
	bare := strings.TrimRight(name, "0123456789")
	for i := range x.suffixes {
		e := &x.suffixes[i]
		if (strings.HasSuffix(name, e.Property) || bare != "" && strings.HasSuffix(bare, e.Property)) &&
			(e.Type == "" || e.Type == typ) && (best == nil || better(e, best)) {
			best = e
		}
	}
	return best
}

// digitRuns is name with each run of digits as an N, which is how a rule names the number in a dotted name.
func digitRuns(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= '0' && c <= '9' {
			if i == 0 || name[i-1] < '0' || name[i-1] > '9' {
				b.WriteByte('n')
			}
			continue
		}
		b.WriteByte(name[i])
	}
	return b.String()
}

// match is the rule a member name takes, nil for none: each file answers by its own ladder, and a replace rule's answer beats any
// other, then the earlier file's. A dotted name, an attribute such as Users.2.Password, also takes the rule of its
// digit runs read as N, or of its last part; an annotation or an action is read whole, and an action takes no suffix
// rule: it is named for what it does, so a name ending as a credential's says nothing of what it holds.
func (s *Set) match(name, typ string) *entry {
	name = strings.ToLower(name)
	var best *entry
	for i := range s.idx {
		if e := s.idx[i].match(name, typ); e != nil && (best == nil || !best.identifier() && e.identifier()) {
			best = e
		}
	}
	return best
}

func (x *index) match(name, typ string) *entry {
	if e := x.lookup(name, typ, !strings.HasPrefix(name, "#")); e != nil {
		return e
	}
	if strings.ContainsAny(name, "@#") || !strings.Contains(name, ".") {
		return nil
	}
	if e := x.lookup(digitRuns(name), typ, false); e != nil {
		return e
	}
	return x.lookup(name[strings.LastIndexByte(name, '.')+1:], typ, true)
}

// Kind is what a hit is.
type Kind int

const (
	Identify Kind = iota // a value to collect
	Keep                 // a property holding no identifier
	Review               // a property kept and listed for the report
	Plain                // a string a member of the vocabulary class holds alone
	Rough                // a number an identifier's rule names, too short to sweep for
)

// Hit is a value or property a rule names. An Identify hit has its original and, for a string, its offset in the
// body, or -1; a Keep hit is at the offset in the body of a kept property's string, a Rough one at its number's; a Review
// hit has its property's path, and its string's offset, or -1.
type Hit struct {
	Kind     Kind
	Offset   int
	Original identity.Original
	Fallback bool // the value did not parse as its class and was taken for a serial
	// Short says the value is too short to sweep for: it is an original where it stands alone. Its class is a name's or an
	// account's, whose pseudonyms are not of its length.
	Short bool
	Guess Guess
	// Names and Index are a Review hit's path: the member names and array indexes as written, and which are indexes.
	// An Identify hit has Names too, valid only while f runs.
	Names []string
	Index []bool
	// Value is a Plain or a Keep hit's string.
	Value string
	// SKU says that the string is a SKU by base's rule. The hit has its original whether it is Identify or, where the part
	// number or the model beside it has the same text, Keep.
	SKU bool
	// Rule is the rule an Identify hit's value took.
	Rule Origin
}

// Origin is a rule as its file writes it.
type Origin struct {
	File, Property, Type string
	Suffix               bool
}

func (s *Set) origin(e *entry) Origin {
	if e.kind.guess != Ruled {
		return Origin{File: "the member's name"}
	}
	return Origin{s.files[e.file].Name, e.name, e.Type, e.Suffix}
}

// Skip says whether a value of class c is no identifier: by its class's floor, a placeholder, or under four ASCII
// letters and digits and runes beyond ASCII.
func (s *Set) Skip(c identity.Class, v string) bool {
	switch facts.Floor(c) {
	case facts.FloorNone:
		return false
	case facts.FloorPlaceholder:
		return s.placeholders[strings.ToLower(v)]
	}
	if s.placeholders[strings.ToLower(v)] {
		return true
	}
	n := 0
	for _, r := range v {
		// A rune beyond ASCII, or a byte that is not UTF-8, may be a letter of a script or an encoding not read.
		if r >= utf8.RuneSelf || unicode.IsLetter(r) || unicode.IsDigit(r) {
			if n++; n >= 4 {
				return false
			}
		}
	}
	return true
}

// Host is the host a URL or a host and port names, without brackets; empty for none.
func Host(target string) string {
	t := target
	if i := strings.Index(t, "://"); i >= 0 {
		t = t[i+3:]
	}
	if i := strings.IndexAny(t, "/?#"); i >= 0 {
		t = t[:i]
	}
	if at := strings.LastIndexByte(t, '@'); at >= 0 {
		t = t[at+1:]
	}
	if strings.HasPrefix(t, "[") {
		if j := strings.IndexByte(t, ']'); j > 0 {
			return t[1:j]
		}
		return ""
	}
	if h, _, err := net.SplitHostPort(t); err == nil {
		return h
	}
	return t
}

// address classes v under a rule of class ip or name: an address, a name, or neither (ok false, a serial).
func address(v string) (c identity.Class, kept, ok bool) {
	if a, _, _, ok := identity.ParseAddr(v); ok {
		return identity.IP, identity.Kept(a), true
	}
	if isName(v) {
		return identity.Name, false, true
	}
	return "", false, false
}

// identify is the hit that rule r makes of a string, if it is an original.
func (s *Set) identify(r *entry, v string) (Hit, bool) {
	h := Hit{Kind: Identify, Offset: -1, Rule: s.origin(r), Guess: r.kind.guess}
	switch identity.Class(r.Class) {
	case identity.Secret, identity.Cert, identity.Timestamp:
	default:
		v = Unpadded(v)
	}
	// What a scan finds of its own has the pseudonym of its own class, wherever else it stands: a name's words give it no other.
	if c, ok := Shaped(v); ok && r.kind.guess != Ruled && r.Class != string(identity.Secret) {
		h.Original, h.Fallback, ok = s.classify(Rule{Class: string(c)}, v)
		return h, ok
	}
	if s.short(r.Rule, v) {
		h.Short, h.Original = true, identity.Original{Class: identity.Name, Value: v}
		if r.Class == string(identity.Account) {
			h.Original.Class = identity.Account
		}
		return h, true
	}
	var ok bool
	h.Original, h.Fallback, ok = s.classify(r.Rule, v)
	return h, ok
}

// Unpadded is v without what a firmware fills a field up with: blanks, control characters, and the bytes 0xFF of an erased
// memory, which come as they are, as U+00FF or as U+FFFD. Another byte that is not UTF-8 may be a letter.
func Unpadded(v string) string {
	pads := func(r rune, size int, at byte) bool {
		return r == ' ' || r == '\u00ff' || r == utf8.RuneError && (size > 1 || at == 0xff) || unicode.IsControl(r)
	}
	for v != "" {
		r, n := utf8.DecodeRuneInString(v)
		if !pads(r, n, v[0]) {
			break
		}
		v = v[n:]
	}
	for v != "" {
		r, n := utf8.DecodeLastRuneInString(v)
		if !pads(r, n, v[len(v)-1]) {
			break
		}
		v = v[:len(v)-n]
	}
	return v
}

// Shaped is the class of a value that is an address, or a UUID or a MAC address in a form that is no serial's too, and no
// more.
func Shaped(v string) (identity.Class, bool) {
	if _, _, _, ok := identity.ParseAddr(v); ok {
		return identity.IP, true
	}
	if !strings.ContainsAny(v, ":-") {
		return "", false
	}
	for _, c := range []identity.Class{identity.UUID, identity.MAC} {
		if _, err := identity.Notations(c, v); err == nil {
			return c, true
		}
	}
	return "", false
}

// Under is the hit that a string makes under a name outside a body, a header's or a label's: by the rule of the name, or by
// what its words say, unless that is a place.
func (s *Set) Under(name, v string) (Hit, bool) {
	e := s.match(name, "")
	if e == nil {
		e = worded(name)
	}
	if e == nil || !e.identifier() || e.kind.guess == Placed || e.leaves(v, false) {
		return Hit{}, false
	}
	return s.identify(e, v)
}

// Short says whether v is a name too short to sweep for.
func (s *Set) Short(v string) bool { return s.short(Rule{Class: string(identity.Name)}, v) }

// short says whether a string under rule r is an original too short to sweep for: one to three letters and digits, no
// placeholder, not zeros alone and no address.
func (s *Set) short(r Rule, v string) bool {
	if v == "" || s.placeholders[strings.ToLower(v)] || strings.Trim(v, "0") == "" {
		return false
	}
	if !facts.ListsShort(identity.Class(r.Class)) {
		return false
	}
	if _, _, _, ok := identity.ParseAddr(v); ok {
		return false
	}
	return s.Skip(identity.Serial, v) && strings.ContainsFunc(v, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}

// classify is the original a string under rule r holds, whether it fell back to a serial, and whether it is
// collected at all.
func (s *Set) classify(r Rule, v string) (o identity.Original, fallback, collect bool) {
	if v == "" {
		return o, false, false
	}
	c := identity.Class(r.Class)
	if plain, ok := identity.Unpad(v); ok && (c == identity.IP || c == identity.Name) {
		v = plain
	}
	o = identity.Original{Class: c, Value: v, Prefix: r.Prefix, Domain: r.Domain, Shaped: r.Image, Image: r.Image}
	switch c {
	case identity.Freetext:
		return o, false, false
	case identity.MAC, identity.UUID:
		digits, err := identity.Notations(c, v)
		if err != nil {
			o.Class, fallback = identity.Serial, true
		} else if d := hwid.Hex(digits[0]); strings.Trim(d, "0") == "" || strings.Trim(d, "f") == "" {
			return o, false, false
		}
	case identity.IP, identity.Name:
		got, kept, ok := address(v)
		switch {
		case !ok && c == identity.Name:
		case !ok:
			o.Class, fallback = identity.Serial, true
		case kept:
			return o, false, false
		default:
			o.Class = got
		}
	case identity.Cert:
		if _, err := identity.Notations(c, v); err != nil {
			o.Class = identity.Secret
		}
	}
	if len(v) > MaxValue {
		o.Class, fallback = identity.Secret, false
	}
	if o.Class == identity.Serial {
		// Some places pad a number to a width and others do not. It is one number, so the padding is no part of it.
		v = Unpadded(v)
		o.Value = v
	}
	if s.Skip(o.Class, v) {
		return o, false, false
	}
	if o.Class != identity.Serial {
		o.Prefix = ""
	}
	if o.Class != identity.Name {
		o.Domain = false
	}
	return o, fallback, true
}
