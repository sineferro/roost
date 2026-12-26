// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"math/big"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Original is one collected value: its class, its text as written, and what its rule says of it.
type Original struct {
	Class  Class
	Value  string
	Prefix string // a literal prefix the pseudonym keeps
	Domain bool   // a name that is a domain whole
	Number bool   // a serial written as a JSON number, whose pseudonym is one too
	Shaped bool   // a name drawn in its own shape, letter for letter and digit for digit, as a serial is
	Image  bool   // a shaped name that is an image's name or path, whose file extension is kept
}

// Options are a run's rendering choices.
type Options struct {
	ReplaceOUI bool          // a MAC's OUI becomes 02:5A:5A
	TimeShift  time.Duration // added to every timestamp
	// Reported says whether the residual scan would report a text; a serial or session pseudonym it would
	// report is drawn again.
	Reported func(string) bool
	// Taken says whether a pseudonym of class c is held elsewhere, as another replica's; one that is is drawn again. It is asked
	// in lower case, and of a GUID, whose class is Serial, by its 16 digits in a row, with no 0x and no separators, however the
	// original is spelled: the form that Class.Held gives. It is asked too of the MAC address that a GUID is made from, which
	// need not be among the values.
	Taken func(c Class, p string) bool
	// WholeMAC draws a MAC's 24 bits after its OUI, with no marker byte, so draws under different keys rarely meet.
	WholeMAC bool
	// Held are the pseudonyms an earlier run gave, by their originals. A serial of hex digits keeps one that was drawn under this
	// key as such a serial was before: from the whole alphabet, or a GUID from its text as it is spelled.
	Held map[string]string
	// Carried is how many of the values, the first ones, an earlier run drew. No other value takes a pseudonym from them.
	Carried int
}

var (
	// ErrIPv4Full is the refusal of more distinct IPv4 addresses than the reserved networks hold.
	ErrIPv4Full = errors.New("identity: more IPv4 addresses than the reserved networks hold")
	// ErrExhausted is the refusal of values that leave too few unused pseudonyms to draw.
	ErrExhausted = errors.New("identity: no unused pseudonym")
)

// MaxIPv4 is the most distinct IPv4 addresses the two reserved networks hold.
const MaxIPv4 = 508

const (
	// maxRedraws bounds the draws of one value, so a class that cannot give another pseudonym ends in an error.
	maxRedraws = 1 << 16
	// maxTotalRedraws bounds the redraws of a run, so values crafted to collide cannot make it slow.
	maxTotalRedraws = 1 << 20
	// plainDraws is the draws a serial gets in its own shape before it takes letters the scan never reports.
	plainDraws = 8
)

type ck struct {
	class Class
	canon string
	flag  bool // the original's Domain or its Number, or that it is a GUID, which no scan is asked of
}

type drawer struct {
	key       []byte
	o         Options
	originals map[string]bool
	macs      map[string]bool
	taken     map[Class]map[string]bool
	memo      map[ck]string
	used4     [2]int
	cap4      [2]int // addresses of each reserved network no original holds
	net6      map[[8]byte][8]byte
	redraws   int
}

var errNotOfClass = errors.New("identity: not a value of its class")

// Pseudonyms draws each value's pseudonym under key, in the order given, which is collection order, but for the GUIDs made from
// a MAC address, which come after the rest, and writes each in its value's own notation.
func Pseudonyms(key []byte, values []Original, o Options) ([]string, error) {
	d := &drawer{key: key, o: o, originals: map[string]bool{}, macs: map[string]bool{},
		taken: map[Class]map[string]bool{}, memo: map[ck]string{}, net6: map[[8]byte][8]byte{}, cap4: [2]int{254, 254}}
	v4 := map[netip.Addr]bool{}
	for _, v := range values {
		d.originals[strings.ToLower(v.Value)] = true
		switch v.Class {
		case Serial:
			d.originals[heldSerial(v.Value)] = true
		case MAC, UUID:
			d.originals[Hex(v.Value)] = true
			if v.Class == MAC {
				d.macs[Hex(v.Value)] = true
			}
		case IP:
			if a, _, _, ok := ParseAddr(v.Value); ok && a.Is4() && !Kept(a) && a.As4()[3] != 0 && a.As4()[3] != 255 {
				if !v4[a] {
					if n := reservedNet(a); n >= 0 {
						d.cap4[n]--
					}
				}
				v4[a] = true
			}
		}
	}
	if len(v4) > d.cap4[0]+d.cap4[1] {
		return nil, ErrIPv4Full
	}
	out := make([]string, len(values))
	// A GUID made from an address draws that too, so it comes after the addresses that are shown, which keep what they had.
	var turns [4][]int
	for i, v := range values {
		turn := 0
		if i >= o.Carried {
			turn = 2
		}
		if addressIn(v) != "" {
			turn++
		}
		turns[turn] = append(turns[turn], i)
	}
	for _, i := range slices.Concat(turns[:]...) {
		p, err := d.render(values[i])
		if err != nil {
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// Hex is the hex digits of s in lower case, all else dropped.
func Hex(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if c := s[i]; isHexByte(c) {
			b.WriteByte(c | 0x20)
		}
	}
	return b.String()
}

func (d *drawer) render(v Original) (string, error) {
	if !v.Class.Known() {
		return "", errUnknownClass
	}
	return v.Class.info().draw(d, v)
}

// unique draws a pseudonym for k, drawing again while it equals a collected original or an earlier
// pseudonym of the class, and remembers it.
func (d *drawer) unique(c Class, k ck, gen func(n int) string) (string, error) {
	if p, ok := d.memo[k]; ok {
		return p, nil
	}
	if d.taken[c] == nil {
		d.taken[c] = map[string]bool{}
	}
	// A number cannot take the scan-proof form, which has no digits, nor a GUID, which is all hex.
	shaped := (c == Serial || c == Session) && d.o.Reported != nil && !k.flag
	for n := range maxRedraws {
		p := gen(n)
		low := strings.ToLower(p)
		if d.originals[low] || d.taken[c][low] || shaped && d.o.Reported(p) || d.o.Taken != nil && d.o.Taken(c, low) {
			if d.redraws++; d.redraws > maxTotalRedraws {
				break
			}
			continue
		}
		d.taken[c][low] = true
		d.memo[k] = p
		return p, nil
	}
	return "", ErrExhausted
}

// imageExt is an image's file extension, its dot included: one to five letters and digits after the last dot of the
// last path segment; empty for none.
func imageExt(v string) string {
	base := v[strings.LastIndexByte(v, '/')+1:]
	i := strings.LastIndexByte(base, '.')
	if i < 0 || len(base)-i > 6 || len(base)-i < 2 {
		return ""
	}
	for _, c := range []byte(base[i+1:]) {
		if c < '0' || c > '9' && c < 'A' || c > 'Z' && c < 'a' || c > 'z' {
			return ""
		}
	}
	return base[i:]
}

// hexRun says whether v is 32 or more hex digits and nothing else.
func hexRun(v string) bool {
	return len(v) >= 32 && strings.Trim(v, "0123456789abcdefABCDEF") == ""
}

// hexID is an identifier of 64 bits in hex, 16 hex digits, and the 0x or 0X before them, if any. Without one a letter must be
// among the digits: digits alone are told from a decimal number by nothing, and any draw of them is hex already.
func hexID(v string) (mark, digits string, ok bool) {
	mark, v = cutMark(v)
	ok = len(v) == 16 && strings.Trim(v, "0123456789abcdefABCDEF") == "" && (mark != "" || strings.ContainsAny(v, "abcdefABCDEF"))
	return mark, v, ok
}

// markedHex renders a hex run or a session value as the scan knows for a pseudonym: its length, all hex and 5a5a5a5a
// first. A session is lower case. In a hex run each letter takes the case of the original's character at its place,
// and a digit's place takes the case the original's letters all share, lower case when they differ or there are none.
func markedHex(key []byte, v Original, n int) string {
	s := newStream(key, n, string(v.Class), v.Value)
	upper := strings.ToLower(v.Value) != v.Value && strings.ToUpper(v.Value) == v.Value
	b := make([]byte, len(v.Value))
	s.fillHex(b[copy(b, "5a5a5a5a"):])
	if v.Class == Session {
		return string(b)
	}
	for i, c := range b {
		if o := v.Value[i]; c >= 'a' && (o >= 'A' && o <= 'Z' || upper && (o < 'a' || o > 'z')) {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// wrapped is an identifier that says its kind before its digits, as a DurableName does.
var wrapped = regexp.MustCompile(`^(?i:naa\.|eui\.|wwn-0x)([0-9a-fA-F]{16}|[0-9a-fA-F]{32})$`)

// wrappedHex renders a serial of hex digits that something stands before or between, so that a client reads it still: one
// that says its kind, and digits in pairs, as a certificate's number is written, in the scan's marked form where they are
// enough to be told apart in it.
func wrappedHex(key []byte, v Original, n int) (string, bool) {
	digits := v
	digits.Shaped = true
	if m := wrapped.FindStringSubmatchIndex(v.Value); m != nil {
		digits.Value = v.Value[m[2]:]
		return v.Value[:m[2]] + markedHex(key, digits, n), true
	}
	pairs := (len(v.Value) + 1) / 3
	if !isHexPairs(v.Value) || pairs < 2 || pairs < 8 && strings.Contains(v.Value, "-") {
		return "", false
	}
	if pairs < 6 {
		return serial(key, v, n, hexLetters), true
	}
	digits.Value = Hex(v.Value)
	return writeHex(v.Value, markedHex(key, digits, n)), true
}

func hex8(s *stream) string {
	b := make([]byte, 8)
	s.fillHex(b)
	return string(b)
}

func isHexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// isHexPairRun says whether v is hex digits in eight pairs or more, which the scan reports.
func isHexPairRun(v string) bool { return len(v) >= 8*3-1 && isHexPairs(v) }

func isHexPairs(v string) bool {
	if (len(v)+1)%3 != 0 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if i%3 == 2 {
			if c != ':' && c != '-' {
				return false
			}
		} else if !isHexByte(c) {
			return false
		}
	}
	return true
}

// serial renders a serial or session value: each letter by an ASCII letter of its case, each digit by an ASCII
// digit, the first nonzero digit by a nonzero one, each other rune beyond ASCII and each byte that is not UTF-8
// by a lower-case ASCII letter, all else kept. Letters are drawn from the first of the alphabet, as many as letters
// says. Of all of them, from the plainDraws-th redraw on, but for a number, digits too become letters, and letters are drawn
// from g to z, so no hex, address, run or mail shape is left for the scan.
func serial(key []byte, v Original, n int, letters byte) string {
	s := newStream(key, n, string(v.Class), v.Prefix, v.Value)
	if isHexPairRun(v.Value) {
		b := []byte(v.Value)
		lower := strings.ContainsAny(v.Value, "abcdef")
		for i := 0; i < len(b); i += 3 {
			b[i] = 'G' + s.intn(20)
			b[i+1] = hexDigit[s.intn(16)]
			if lower {
				b[i] += 'a' - 'A'
			} else if b[i+1] >= 'a' {
				b[i+1] -= 'a' - 'A'
			}
		}
		return string(b)
	}
	start := 0
	if v.Prefix != "" && strings.HasPrefix(v.Value, v.Prefix) {
		start = len(v.Prefix)
	}
	hard := n >= plainDraws && !v.Number && letters == allLetters
	letter := func(base byte) byte {
		if hard {
			return base + 6 + s.intn(20)
		}
		return base + s.intn(letters)
	}
	b := []byte(v.Value[:start])
	value, exponent := v.Value, ""
	if v.Number {
		if i := strings.IndexAny(value, "eE"); i >= 0 {
			value, exponent = value[:i], value[i:]
		}
	}
	leading := true
	for rest := value[start:]; rest != ""; {
		r, size := utf8.DecodeRuneInString(rest)
		switch {
		case r == utf8.RuneError && size <= 1, r >= utf8.RuneSelf && !unicode.IsUpper(r) && !unicode.IsDigit(r):
			b = append(b, letter('a'))
		case unicode.IsUpper(r):
			b = append(b, letter('A'))
		case unicode.IsLetter(r), hard && unicode.IsDigit(r):
			b = append(b, letter('a'))
		case unicode.IsDigit(r) && leading && r != '0':
			b = append(b, '1'+s.intn(9))
		case unicode.IsDigit(r):
			b = append(b, '0'+s.intn(10))
		case hard && r == '@':
			b = append(b, '-')
		default:
			b = append(b, rest[:size]...)
		}
		leading = leading && !unicode.IsDigit(r)
		rest = rest[size:]
	}
	return string(b) + exponent
}

// upperStyle says whether a notation is written in upper case: it has letters, and none is lower case.
func upperStyle(v string) bool {
	return strings.ContainsAny(v, "ABCDEF") && !strings.ContainsAny(v, "abcdef")
}

// writeHex writes digits in v's notation and case.
func writeHex(v, digits string) string {
	if upperStyle(v) {
		digits = strings.ToUpper(digits)
	}
	mark, bare := cutMark(v)
	b := []byte(bare)
	k := 0
	for i, c := range b {
		if isHexByte(c) {
			b[i] = digits[k]
			k++
		}
	}
	return mark + string(b)
}

func (d *drawer) hex(v Original) (string, error) {
	canon := Hex(v.Value)
	want := 12
	if v.Class == UUID {
		want = 32
	}
	if len(canon) != want {
		return "", errNotOfClass
	}
	if strings.Trim(canon, "0") == "" || strings.Trim(canon, "f") == "" {
		return v.Value, nil
	}
	core, err := d.hexCore(v.Class, canon)
	if err != nil {
		return "", err
	}
	return writeHex(v.Value, core), nil
}

func (d *drawer) hexCore(c Class, canon string) (string, error) {
	return d.unique(c, ck{c, canon, false}, func(n int) string {
		s := newStream(d.key, n, string(c), canon)
		if c == MAC {
			oui := canon[:6]
			if d.o.ReplaceOUI {
				oui = "025a5a"
			}
			b := []byte(oui + "5a0000")
			first := 8
			if d.o.WholeMAC {
				first = 6
			}
			s.fillHex(b[first:])
			return string(b)
		}
		b := []byte("5a5a5a5a" + strings.Repeat("0", 24))
		s.fillHex(b[8:])
		b[12] = canon[12]
		nibble := hexVal(canon[16])&0xc | s.intn(4)
		b[16] = hexDigit[nibble]
		return string(b)
	})
}

func (d *drawer) domain(rest string) string {
	return "dom-" + hex8(newStream(d.key, 0, "domain", rest)) + ".invalid"
}

func (d *drawer) name(v Original) (string, error) {
	canon := strings.ToLower(v.Value)
	dot := ""
	if strings.HasSuffix(canon, ".") {
		canon, dot = canon[:len(canon)-1], "."
	}
	if canon == "" {
		return "", errNotOfClass
	}
	if v.Domain {
		return d.domain(canon) + dot, nil
	}
	p, err := d.unique(Name, ck{Name, canon, false}, func(n int) string {
		host := hex8(newStream(d.key, n, string(Name), canon))
		if local, dom, ok := strings.Cut(canon, "@"); ok && local != "" {
			return "user-" + host + "@" + d.domain(dom)
		}
		if _, rest, ok := strings.Cut(canon, "."); ok {
			return "host-" + host + "." + d.domain(rest)
		}
		return "host-" + host
	})
	if err != nil {
		return "", err
	}
	return p + dot, nil
}

// shift is a timestamp moved by the shift in its own form: RFC 3339, a date alone, or an epoch number of seconds or
// milliseconds. Any other form, or a time the shift moves past the years RFC 3339 writes, is kept as it was.
func (d *drawer) shift(o Original) string {
	v := o.Value
	if d.o.TimeShift == 0 {
		return v
	}
	inRange := func(t time.Time) bool { return t.Year() >= 0 && t.Year() <= 9999 }
	if o.Number {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || len(v) != 10 && len(v) != 13 {
			return v
		}
		// Ten digits are seconds and thirteen milliseconds of this era; a shift out of that width keeps the value.
		m := n + int64(d.o.TimeShift/time.Second)
		if len(v) == 13 {
			m = n + d.o.TimeShift.Milliseconds()
		}
		if m >= 0 && len(strconv.FormatInt(m, 10)) == len(v) {
			return strconv.FormatInt(m, 10)
		}
		return v
	}
	if t, err := time.Parse(time.DateOnly, v); err == nil {
		if t = t.Add(d.o.TimeShift); inRange(t) {
			return t.Format(time.DateOnly)
		}
		return v
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil || !inRange(t.Add(d.o.TimeShift)) {
		return v
	}
	layout := "2006-01-02T15:04:05"
	if i := strings.IndexByte(v, '.'); i >= 0 {
		frac := 0
		for j := i + 1; j < len(v) && v[j] >= '0' && v[j] <= '9'; j++ {
			frac++
		}
		layout += "." + strings.Repeat("0", frac)
	}
	if strings.HasSuffix(v, "Z") {
		layout += "Z07:00"
	} else {
		layout += "-07:00"
	}
	return t.Add(d.o.TimeShift).Format(layout)
}

var oidCommonName = asn1.ObjectIdentifier{2, 5, 4, 3}

func (d *drawer) cert(v Original) (string, error) {
	block, _ := pem.Decode([]byte(v.Value))
	if block == nil || block.Type != "CERTIFICATE" {
		return "", errNotOfClass
	}
	orig, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", errNotOfClass
	}
	if p, ok := d.memo[ck{Cert, string(block.Bytes), false}]; ok {
		return p, nil
	}
	dn := func(raw []byte) ([]byte, error) {
		var seq pkix.RDNSequence
		if _, err := asn1.Unmarshal(raw, &seq); err != nil {
			return nil, errNotOfClass
		}
		for _, rdn := range seq {
			for i, atv := range rdn {
				s, ok := atv.Value.(string)
				if !ok || len(s) <= 2 {
					continue
				}
				p, err := d.name(Original{Class: Name, Value: s})
				if err != nil {
					return nil, err
				}
				if atv.Type.Equal(oidCommonName) && !strings.Contains(s, ".") {
					p += ".invalid"
				}
				rdn[i].Value = p
			}
		}
		return asn1.Marshal(seq)
	}
	subject, err := dn(orig.RawSubject)
	if err != nil {
		return "", err
	}
	issuer := subject
	if !bytes.Equal(orig.RawIssuer, orig.RawSubject) {
		if issuer, err = dn(orig.RawIssuer); err != nil {
			return "", err
		}
	}
	s := newStream(d.key, 0, string(Cert), string(block.Bytes))
	priv := ed25519.NewKeyFromSeed(s.bytes(ed25519.SeedSize))
	parentKey := priv
	if !bytes.Equal(issuer, subject) {
		parentKey = ed25519.NewKeyFromSeed(s.bytes(ed25519.SeedSize))
	}
	serialBytes := s.bytes(8)
	serialBytes[0] &= 0x7f
	tpl := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(serialBytes), RawSubject: subject,
		NotBefore: orig.NotBefore, NotAfter: orig.NotAfter,
	}
	for _, n := range orig.DNSNames {
		if strings.Trim(n, ".") == "" {
			continue
		}
		p, err := d.name(Original{Class: Name, Value: n})
		if err != nil {
			return "", err
		}
		tpl.DNSNames = append(tpl.DNSNames, p)
	}
	for _, ip := range orig.IPAddresses {
		a, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		p, err := d.ip(Original{Class: IP, Value: a.Unmap().String()})
		if err != nil {
			return "", err
		}
		tpl.IPAddresses = append(tpl.IPAddresses, netip.MustParseAddr(p).AsSlice())
	}
	parent := tpl
	if !bytes.Equal(issuer, subject) {
		parent = &x509.Certificate{SerialNumber: big.NewInt(1), RawSubject: issuer, NotBefore: orig.NotBefore,
			NotAfter: orig.NotAfter}
	}
	der, err := x509.CreateCertificate(nil, tpl, parent, priv.Public(), parentKey)
	if err != nil {
		return "", errNotOfClass
	}
	p := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	d.memo[ck{Cert, string(block.Bytes), false}] = p
	return p, nil
}
