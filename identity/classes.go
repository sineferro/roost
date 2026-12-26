// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/sineferro/roost/internal/credential"
	"github.com/sineferro/roost/internal/instant"
)

// Class is the kind of identifier a value is.
type Class string

// The classes. A class is added by its constant, its entries in the table below and in that of package facts, a draw
// function and the rule data that names properties of it. The consumers that decide what to do with each class (the
// sanitizer's sweep forms and printed kinds, a replica's served classes) list them in maps of their own, which tests hold
// complete.
const (
	Serial    Class = "serial"
	UUID      Class = "uuid"
	MAC       Class = "mac"
	IP        Class = "ip"
	Name      Class = "name"
	Account   Class = "account"
	Cert      Class = "cert"
	Freetext  Class = "freetext"
	Timestamp Class = "timestamp"
	Session   Class = "session"
	Secret    Class = "secret"
)

// info is how a class is written and drawn, as a fact of the class; package facts holds the rest of what the tree knows of
// one. What one consumer does with a class, such as which classes the sanitizer prints or a replica serves, is that
// consumer's own map over Classes. Every field but class and draw are optional. A class not in the table has no entry:
// asking one anything but Known panics, so no answer of "no" can stand for a class nobody classified.
type info struct {
	class     Class
	notations func(value string) ([]string, error) // nil: the value alone
	draw      func(d *drawer, v Original) (string, error)
	// composite says a value of the class is made of other values, so it may hold them; multiline, that it
	// is written on more than one line.
	composite, multiline bool
	// admits says a value is well formed for the class, so collection may take it: nil, always.
	admits func(value string) bool
	// canon keys an original in an identity map, and is the value as written when nil; spelling tells two spellings
	// of a value apart for a replica's draw, and held is the form under which a replica holds a pseudonym, so no
	// other draws it, both lower case when nil. They differ for names and addresses, whose two maps and one draw
	// have kept their own keys.
	canon, spelling, held func(value string) string
	// drawn says a text is a pseudonym of the class, which the scan does not report.
	drawn func(text string) bool
}

// table is the classes, in the order a rule file's vocabulary lists them.
var table = []info{
	{class: Serial, draw: drawSerial, held: heldSerial, drawn: markedPrefix},
	{class: UUID, notations: hexForms(UUID, uuidForms), draw: drawHex,
		admits: hexAdmits(UUID, uuidForms), canon: Hex, spelling: Hex, held: Hex, drawn: uuidDrawn},
	{class: MAC, notations: hexForms(MAC, macForms), draw: drawHex,
		admits: hexAdmits(MAC, macForms), canon: Hex, spelling: Hex, held: Hex, drawn: macDrawn},
	{class: IP, draw: drawIP, admits: addressAdmits,
		spelling: func(v string) string { return v }, held: heldAddress, drawn: drawnText},
	{class: Name, draw: drawName, canon: nameCanon, drawn: drawnName},
	{class: Account, draw: drawAccount},
	{class: Cert, notations: certNotations, draw: drawCert, multiline: true},
	{class: Freetext, draw: drawFree, composite: true},
	{class: Timestamp, draw: drawTimestamp},
	{class: Session, draw: drawSerial},
	{class: Secret, notations: secretNotations, draw: drawSecret, composite: true},
}

var byClass = func() map[Class]*info {
	m := make(map[Class]*info, len(table))
	for i := range table {
		m[table[i].class] = &table[i]
	}
	return m
}()

func (c Class) info() *info {
	if s, ok := byClass[c]; ok {
		return s
	}
	panic("identity: a class that is not in the table")
}

// Parse is the class a text names, for a text from a file or a request, which is refused when it names none.
func Parse(text string) (Class, error) {
	if c := Class(text); c.Known() {
		return c, nil
	}
	return "", errUnknownClass
}

// Classes are the classes, in the order a rule file's vocabulary lists them.
func Classes() []Class {
	out := make([]Class, len(table))
	for i := range table {
		out[i] = table[i].class
	}
	return out
}

// Known says whether c is a class.
func (c Class) Known() bool { _, ok := byClass[c]; return ok }

// Composite says a value of the class is made of other values, so it may hold them.
func (c Class) Composite() bool { return c.info().composite }

// Multiline says a value of the class is written on more than one line.
func (c Class) Multiline() bool { return c.info().multiline }

// Admits says a value is well formed for the class, so collection may take it.
func (c Class) Admits(value string) bool {
	if a := c.info().admits; a != nil {
		return a(value)
	}
	return true
}

// Canon is the key of an original of the class in an identity map.
func (c Class) Canon(value string) string {
	if f := c.info().canon; f != nil {
		return f(value)
	}
	return value
}

// Spelling is what tells two spellings of a value apart for a replica's draw.
func (c Class) Spelling(value string) string {
	if f := c.info().spelling; f != nil {
		return f(value)
	}
	return strings.ToLower(value)
}

// Held is the form under which a replica holds a pseudonym of the class, so no other draws it.
func (c Class) Held(pseudonym string) [2]string {
	if f := c.info().held; f != nil {
		return [2]string{string(c), f(pseudonym)}
	}
	return [2]string{string(c), strings.ToLower(pseudonym)}
}

// Drawn says a text is a pseudonym of the class, which the scan does not report.
func (c Class) Drawn(text string) bool {
	d := c.info().drawn
	return d != nil && d(text)
}

func hexForms(c Class, forms []form) func(string) ([]string, error) {
	return func(v string) ([]string, error) { return hexNotations(c, v, forms) }
}

func hexAdmits(c Class, forms []form) func(string) bool {
	return func(v string) bool { _, err := hexNotations(c, v, forms); return err == nil }
}

func addressAdmits(v string) bool {
	a, _, _, ok := ParseAddr(v)
	return ok && !Kept(a)
}

func heldAddress(p string) string {
	if a, _, _, ok := ParseAddr(p); ok {
		return a.String()
	}
	return strings.ToLower(p)
}

// heldSerial is the digits of a GUID, which is one identifier in all its spellings.
func heldSerial(p string) string {
	if digits, ok := guidDigits(p); ok {
		return digits
	}
	return strings.ToLower(p)
}

func nameCanon(v string) string { return strings.TrimSuffix(strings.ToLower(v), ".") }

// markedPrefix says a text starts with the digits a marked hex pseudonym starts with.
func markedPrefix(t string) bool { return len(t) >= 8 && strings.EqualFold(t[:8], "5a5a5a5a") }

func uuidDrawn(t string) bool { return strings.HasPrefix(Hex(t), "5a5a5a5a") }

// macDrawn says the marker byte after the OUI is there. The scan asks it of twelve digits.
func macDrawn(t string) bool { d := Hex(t); return len(d) >= 8 && d[6:8] == "5a" }

func drawnText(t string) bool {
	a, _, _, ok := ParseAddr(t)
	return ok && DrawnAddr(a)
}

// drawnNames are the names a certificate the sanitizer wrote holds, and nothing else.
var drawnNames = regexp.MustCompile(`^(host-[0-9a-f]{8}(\.invalid|\.dom-[0-9a-f]{8}\.invalid)?|dom-[0-9a-f]{8}\.invalid|` +
	`user-[0-9a-f]{8}@dom-[0-9a-f]{8}\.invalid)\.?$`)

func drawnName(t string) bool { return drawnNames.MatchString(t) }

// DrawnAddr says whether a is in a network pseudonym addresses are drawn from: the two reserved IPv4 networks, and
// the half of 2001:db8::/32 whose 33rd bit is clear.
func DrawnAddr(a netip.Addr) bool {
	if a.Is4() {
		return reservedNet(a) >= 0
	}
	b := a.As16()
	return b[0] == 0x20 && b[1] == 0x01 && b[2] == 0x0d && b[3] == 0xb8 && b[4]&0x80 == 0
}

// The letters a serial's are drawn from, of the alphabet's first.
const (
	allLetters = 26
	hexLetters = 6
)

func drawSerial(d *drawer, v Original) (string, error) {
	digits, ok := guidDigits(v.Value)
	// Of a number written with an exponent only the part before it is drawn.
	if !ok || v.Class != Serial || v.Number && strings.Contains(digits, "e") {
		return d.spelled(v)
	}
	p, err := d.guid(v, digits)
	if held, ok := d.o.Held[v.Value]; err != nil || !ok || held == p {
		return p, err
	}
	if before, err := d.spelled(v); err != nil || before == d.o.Held[v.Value] {
		return before, err
	}
	return p, nil
}

// guid draws a GUID from its digits alone, so that it has one pseudonym however it is spelled. One made from a MAC address has
// the pseudonym made so from the address's, unless that is taken. The scan would report many a spelling of any, so it is not
// asked: it knows those of a run by their list.
func (d *drawer) guid(v Original, digits string) (string, error) {
	bare := Original{Class: Serial, Value: digits, Prefix: v.Prefix}
	if v.Prefix != "" && strings.HasPrefix(v.Value, v.Prefix) {
		_, prefix := cutMark(v.Prefix)
		bare.Prefix = Hex(prefix)
	}
	k, made := ck{Serial, bare.Prefix + "\x00" + digits, true}, d.madeFrom(addressIn(v), digits)
	if strings.HasPrefix(digits, bare.Prefix) && !strings.HasPrefix(made, bare.Prefix) {
		made = "" // the rule's prefix goes first
	}
	if made != "" {
		k.canon = digits
	}
	p, err := d.unique(Serial, k, func(n int) string {
		if n == 0 && made != "" {
			return made
		}
		return serial(d.key, bare, n, hexLetters)
	})
	if err != nil {
		return "", err
	}
	// Each letter takes the case of the one at its place, if any.
	b := []byte(writeHex(v.Value, p))
	for i, c := range []byte(v.Value) {
		if c >= 'A' && c <= 'F' && b[i] >= 'a' {
			b[i] &^= 0x20
		}
	}
	return string(b), nil
}

// addressIn is the MAC address that a GUID is made from, or empty: the digits before and after fffe, as in an EUI-64, or 0300.
// An EUI-64 may be made with the bit 0x02 of the first octet turned. A card's own address has it clear, so where it is set it
// is taken for turned; one made from an address that has it set is so taken for another's. A GUID of decimal digits alone may be
// a serial number.
func addressIn(v Original) string {
	digits, ok := guidDigits(v.Value)
	if v.Class != Serial || !ok || strings.Trim(digits, "0123456789") == "" {
		return ""
	}
	mac := digits[:6] + digits[10:]
	switch digits[6:10] {
	case "fffe":
		mac = mac[:1] + string(hexDigit[hexVal(mac[1])&^2]) + mac[2:]
	case "0300":
	default:
		return ""
	}
	return Digits(mac) // none for a placeholder
}

// GUIDsOf are the digits of the GUIDs that may be made from a MAC address, in any spelling of it: with fffe in its middle, the
// bit 0x02 of the first octet as it is and turned, and with 0300. A placeholder gives none.
func GUIDsOf(mac string) []string {
	d := Digits(mac)
	if len(d) != MACDigits {
		return nil
	}
	turned := d[:1] + string(hexDigit[hexVal(d[1])^2]) + d[2:6]
	return []string{d[:6] + "fffe" + d[6:], turned + "fffe" + d[6:], d[:6] + "0300" + d[6:]}
}

// madeFrom is the pseudonym of the GUID of digits made from the one of mac, the address in it, as the GUID was from that; empty
// where there is none.
func (d *drawer) madeFrom(mac, digits string) string {
	if mac == "" {
		return ""
	}
	p, err := d.hexCore(MAC, mac)
	if err != nil {
		return "" // no address of the maker is left, and a GUID needs none
	}
	turned := hexVal(mac[1]) ^ hexVal(digits[1])
	return p[:1] + string(hexDigit[hexVal(p[1])^turned]) + p[2:6] + digits[6:10] + p[6:]
}

// spelled draws a serial or a session from its text as it is written, as a GUID was too before it was drawn from its digits.
func (d *drawer) spelled(v Original) (string, error) {
	return d.unique(v.Class, ck{v.Class, v.Prefix + "\x00" + v.Value, v.Number}, func(n int) string {
		if v.Shaped && (v.Class == Session || hexRun(v.Value)) {
			return markedHex(d.key, v, n)
		}
		p := serial(d.key, v, n, allLetters)
		if v.Class != Serial || d.o.Held[v.Value] == p {
			return p
		}
		if r, ok := wrappedHex(d.key, v, n); ok {
			return r
		}
		mark, digits, ok := hexID(v.Value)
		if !ok {
			return p
		}
		bare := v
		bare.Value, bare.Prefix = digits, strings.TrimPrefix(v.Prefix, mark)
		return mark + serial(d.key, bare, n, hexLetters)
	})
}

func drawHex(d *drawer, v Original) (string, error) { return d.hex(v) }

func drawIP(d *drawer, v Original) (string, error) { return d.ip(v) }

func drawName(d *drawer, v Original) (string, error) {
	if !v.Shaped {
		return d.name(v)
	}
	return d.unique(Name, ck{Name, "\x00" + v.Value, true}, func(n int) string {
		if !v.Image {
			return serial(d.key, v, n, allLetters)
		}
		ext := imageExt(v.Value)
		stem := v
		stem.Value = v.Value[:len(v.Value)-len(ext)]
		return serial(d.key, stem, n, allLetters) + ext
	})
}

func drawAccount(d *drawer, v Original) (string, error) {
	return d.unique(Account, ck{Account, v.Value, false}, func(n int) string {
		return "user-" + hex8(newStream(d.key, n, string(Account), v.Value))
	})
}

func drawSecret(_ *drawer, v Original) (string, error) {
	return credential.Redaction(len(v.Value)), nil
}

func drawCert(d *drawer, v Original) (string, error) { return d.cert(v) }

func drawTimestamp(d *drawer, v Original) (string, error) {
	moved, _ := instant.Shift(v.Value, d.o.TimeShift)
	return moved, nil
}

func drawFree(_ *drawer, v Original) (string, error) { return v.Value, nil }
