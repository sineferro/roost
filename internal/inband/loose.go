// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/credential"
)

// loose is a stretch of a kept text that what stands before it, or its form, tells to be a site's own: a value after a label
// inside the text, a URL, an address of mail or a host's full name.
type loose struct {
	at, end int
	serial  bool // the label is of a serial number or a tag, and not of a host or a person
}

var (
	looseLabel = regexp.MustCompile(`(?i)([a-z]?s/?n(?:[ _-]?(?:number|num|no|nr|id)\b\.?)?|(?:svc|service)[ _-]?tag)|` +
		`(serial(?:[ _-]?(?:number|num|no|nr|id)\b\.?)?|asset(?:[ _-]?(?:tag|number|no|id)\b\.?)?)|(tag)|` +
		`(host(?:[ _-]?name)?\b)|((?:user(?:[ _-]?(?:name|id))?|owner)\b)|(pass(?:word|wd|phrase)|pwd?|secret)`)
	// looseVerb stands between a label and its value in a sentence, and looseNext before a further value of the same label.
	looseVerb   = regexp.MustCompile(`^[ \t]+(?:is|are)\b`)
	looseNext   = regexp.MustCompile(`^(?:[ \t]*[,;&/][ \t]*|[ \t]+and[ \t]+)([^\s,;&/()\[\]{}"'|]+)`)
	looseToken  = regexp.MustCompile(`^["'(\[{]*([^\s,;()\[\]{}"'|]+)`)
	loosePhrase = regexp.MustCompile(`^["'(\[{]*([^,;()\[\]{}"'|]+)`)
	looseURL    = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]{1,15}://[^\s"'<>]*`)
	// looseMail is an address whose host has a letter that no hexadecimal number has, as a place on a bus is one after an @.
	looseMail = regexp.MustCompile(`(?i)[a-z0-9_.+-]+@[a-z0-9.-]*[g-z][a-z0-9.-]*`)
	looseHost = regexp.MustCompile(`([a-zA-Z0-9_-]+(?:\.[a-zA-Z0-9_-]+)+)(?:[:/]\S*)?`)
	// looseFile is a name with dots that is no host's: a driver's file, a device that the kernel numbered, a program that
	// makes file systems, a member of lshw's, a bus and a company.
	looseFile = regexp.MustCompile(`(?i)\.ko(?:\.(?:xz|gz|zst))?$|\.auto$|^mkfs\.fat$|^mount\.(?:fstype|options)$|` +
		`^access\.bus$|^co\.ltd$|^amazon\.com$|^cxl\.(?:io|mem|cache)$`)
	looseIDs    = regexp.MustCompile(`^\[[0-9a-f]{4}(?::[0-9a-f]{4})?\]`) // what lspci writes after a name
	looseSerial = regexp.MustCompile(`^serial-[0-9a-f]{6}-[0-9a-f]{6}`)
	looseDrawn  = regexp.MustCompile(`^(?:serial-[0-9a-f]{6}-[0-9a-f]{6}|(?:host-[0-9a-f]{8}\.?)?(?:dom-[0-9a-f]{8}\.invalid)?)$`)
)

// labelWords are the words that names of devices and the tools' own texts have after a word that is a label elsewhere, as in
// "Host bridge" and "Serial Attached SCSI controller". Nothing before them says that they are a value.
var labelWords = wordSet(`adapter adaptor address and are area assignment ata attached audio based block bridge bus card channel
	communication communications configuration connector console controller cpu data debug defined detect device digital disabled
	dma dmi dram eeprom ehci embedded emmc enabled enhanced express extensible
	fabric firmware flash for format hub i2c id in init interface interfaces io ip is link
	management memory mode name no none not num number of on or over pci pcie peripheral port ports presence present primary
	processor programmable raid registers replaceable root sas sata scsi sd sdio smbus standard uhci wireless xhci
	 secondary service services settings space spi system tag to type
	uart upgradeable usb wire with`)

// labelFrom is an offset of v that no match of looseLabel starts before, or -1 where v has none. The expression takes long to
// pass over a text with no label, which most are, so the first two letters of each are looked for, or one that may fold to such.
func labelFrom(v string) int {
	for i := 1; i < len(v); i++ {
		a, b := v[i-1]|0x20, v[i]|0x20
		var found bool
		switch a {
		case 's':
			found = b == 'n' || b == '/' || b == 'v' || b == 'e'
		case 'a':
			found = b == 's'
		case 't':
			found = b == 'a'
		case 'h':
			found = b == 'o'
		case 'u':
			found = b == 's'
		case 'o':
			found = b == 'w'
		case 'p':
			found = b == 'a' || b == 'w'
		}
		if found || a >= utf8.RuneSelf {
			return max(i-2, 0) // a serial number's label may have a letter before it
		}
	}
	return -1
}

// looseIn finds what of a text is a site's own, in order and apart. Hosts says whether a name with dots may be a host's.
func looseIn(v string, hosts bool, listed func(string) bool) []loose {
	var out []loose
	for at := 0; at < len(v); {
		k := labelFrom(v[at:])
		if k < 0 {
			break
		}
		at += k
		m := looseLabel.FindStringSubmatchIndex(v[at:])
		if m == nil {
			break
		}
		begin := at + m[0]
		l := label{sure: m[2] >= 0, tag: m[6] >= 0, person: m[10] >= 0, secret: m[12] >= 0}
		l.serial = l.sure || m[4] >= 0 || l.tag
		at += m[1]
		l.name = v[begin:at]
		if len(l.name) > 1 && isLower(l.name[0]) && isUpper(l.name[1]) { // the last letter of a word before it
			begin++
		}
		after := begin > 0 && alnum(v[begin-1])
		l.inner = after && l.serial && !l.tag && isUpper(v[begin]) && isLower(v[begin-1]) // as in ChassisSN
		if after && !l.inner || looseSerial.MatchString(v[begin:]) {
			continue
		}
		one, ok := l.value(v, at, listed)
		if !ok {
			continue
		}
		out = append(out, one)
		at = one.end
		for l.serial {
			m := looseNext.FindStringSubmatchIndex(v[at:])
			if m == nil || !another(v[one.at:one.end], v[at+m[2]:at+m[3]]) {
				break
			}
			out = append(out, loose{at: at + m[2], end: at + m[3], serial: true})
			at += m[3]
		}
	}
	if strings.Contains(v, "://") {
		for _, m := range looseURL.FindAllStringIndex(v, -1) {
			out = append(out, loose{at: m[0], end: m[1]})
		}
	}
	if strings.Contains(v, "@") {
		for _, m := range looseMail.FindAllStringIndex(v, -1) {
			out = append(out, loose{at: m[0], end: m[1]})
		}
	}
	if hosts && strings.Contains(v, ".") {
		for _, m := range looseHost.FindAllStringSubmatchIndex(v, -1) {
			if hostName(v[m[2]:m[3]]) {
				out = append(out, loose{at: m[0], end: m[1]})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b loose) int { return a.at - b.at })
	kept := out[:0]
	for _, l := range out {
		if n := len(kept); n > 0 && l.at < kept[n-1].end {
			kept[n-1].end = max(kept[n-1].end, l.end)
			continue
		}
		kept = append(kept, l)
	}
	return kept
}

// another says whether a word after a serial number and a comma is one more: it has as many letters and digits, and a digit.
func another(first, next string) bool {
	return len(next) > minText && len(next) == len(first) && digitsIn(next) > 0
}

func isLower(b byte) bool { return b >= 'a' && b <= 'z' }
func isUpper(b byte) bool { return b >= 'A' && b <= 'Z' }

func digitsIn(v string) int {
	n := 0
	for i := range len(v) {
		if isDigit(v[i]) {
			n++
		}
	}
	return n
}

// label is a word in a text whose value is a site's own.
type label struct {
	name           string
	serial         bool // of a serial number or a tag
	sure           bool // no other word, as SN
	tag            bool // the word tag alone
	person, secret bool
	inner          bool // the end of a longer word
}

// joined says whether a word that stands at the label itself, as in SN0ABC0D0, is its value and not the rest of a name, as in
// SN100. A number of a maker's own may have as many digits as a serial number: one of fewer than seven is taken for a name.
func (l label) joined(word string) bool {
	name, digits := lower(l.name), digitsIn(word)
	switch {
	case l.inner || l.tag:
		return false
	case strings.HasSuffix(name, "tag"):
		return digits > 0 && len(word) > minText
	case name == "asset":
		return digits >= 4 && len(word) > minText && isDigit(word[0])
	}
	return l.sure && digits >= 4 && len(word) >= 7
}

// value is the value after the label, which ends at end.
func (l label) value(v string, end int, listed func(string) bool) (loose, bool) {
	rest := v[end:]
	verb := looseVerb.FindString(rest)
	rest = rest[len(verb):]
	value := strings.TrimLeft(rest, " \t:#=")
	if looseIDs.MatchString(value) {
		return loose{}, false
	}
	sep := rest[:len(rest)-len(value)]
	strict := strings.ContainsAny(sep, ":#=")
	form := looseToken
	if l.person && strict {
		form = loosePhrase
	}
	joined := sep == ""
	dash := joined && value != "" && (value[0] == '-' || value[0] == '_')
	if dash {
		value = value[1:]
	}
	m := form.FindStringSubmatchIndex(value)
	if m == nil {
		return loose{}, false
	}
	word := strings.TrimRight(value[m[2]:m[3]], " \t.:")
	if joined && !dash { // names of devices, as SN100/SN150
		word, _, _ = strings.Cut(word, "/")
	}
	digits := digitsIn(word)
	switch {
	case alnums(word) == 0, credential.Marked(word), looseDrawn.MatchString(word), placeholder(listed, anyShape, word),
		digits == len(word) && digits <= 3: // an ordinal
		return loose{}, false
	case dash && (!l.serial || digits == 0 || len(word) < 5), // a compound, as serial-attached
		joined && !dash && !l.joined(word), // another word
		!joined && !strict && (ownWords(word) || verb != "" && digits == 0 || !l.sure && len(word) == 1),
		l.tag && (!strict || digits < 4), l.secret && (!strict || ownWords(word)):
		return loose{}, false
	}
	at := len(v) - len(value) + m[2]
	return loose{at: at, end: at + len(word), serial: l.serial}, true
}

// ownWords says whether a word, or each of those that a hyphen or a stroke joins, is one of labelWords.
func ownWords(v string) bool {
	for w := range strings.FieldsFuncSeq(lower(v), func(r rune) bool { return r == '-' || r == '/' }) {
		if !labelWords[w] {
			return false
		}
	}
	return true
}

// hostName says whether a name with dots is a host's: its last label is of letters, and it is no number before that, as a
// version is.
func hostName(v string) bool {
	i := strings.LastIndexByte(v, '.')
	last := strings.ReplaceAll(v[i+1:], "-", "")
	letters := func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
	return len(last) >= 2 && !strings.ContainsFunc(last, func(r rune) bool { return !letters(r) }) &&
		strings.ContainsFunc(v[:i], letters) && !looseFile.MatchString(v) && !looseDrawn.MatchString(v)
}

// slotWord is a part of the name of a slot that says no more than which it is. A site may name a slot too.
var slotWord = regexp.MustCompile(`^(?i:(?:slot|pcie?|ocp|riser|bay|nic|nvme|u|m|mezz|mezzanine|lom|gpu|cpu|node|onboard|` +
	`internal|external|left|right|top|bottom|front|rear|upper|lower|port|x)?[0-9]{0,4})$`)

// maxSlotDigits is the most digits of the name of a slot, more than which are a number in groups.
const maxSlotDigits = 5

// slot ends the part of the name of a slot, each of its words kept or taken for a field.
func (c *cutter) slot(v string, place string) {
	if digitsIn(v) > maxSlotDigits {
		c.value(v, rule{kind: unsure}, place)
		return
	}
	for v != "" {
		n := strings.IndexAny(v, " \t-_.:#")
		switch {
		case n == 0:
			c.keep(c.at + 1)
			v = v[1:]
			continue
		case n < 0:
			n = len(v)
		}
		if slotWord.MatchString(v[:n]) {
			c.to(c.at+n, rule{kind: text}, place)
		} else {
			n = len(strings.TrimRight(v, " \t"))
			if i := strings.IndexAny(v, " \t"); i >= 0 {
				n = i
			}
			c.to(c.at+n, rule{kind: unsure}, place)
		}
		v = v[n:]
	}
}
