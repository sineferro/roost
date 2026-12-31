// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/sha256"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/textpair"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

const (
	// maxPassed is the most kept texts a report tells of each file of a capture's output, and maxPassedOf of one field: a
	// machine may well have a thousand sensors.
	maxPassed   = 20000
	maxPassedOf = 5000
	// maxPassedBytes bounds the bytes of all of them, and maxPassedField those of a field's name.
	maxPassedBytes = 1 << 20
	maxPassedField = 160
	// maxPast is the most texts past the bounds that are told apart by their hashes. Of more, each time that one is met counts.
	maxPast = 1 << 20
)

// passing gathers the free texts that an output holds and no rule knows, for its report's kept. A nil one gathers none.
type passing struct {
	held  []heldText
	at    map[passedKey]int
	rooms [outright + 1]room // what each degree of suspicion holds: more than a report shows needs no place
	over  map[[2]string]int  // by file and field, or by file alone, how many texts no room took
	past  map[passedKey]bool
	// doubts are, by file, how many of the texts that no room took may be secrets, and hidden how many of those not shown.
	doubts, hidden map[string]int

	paths     []pathName // in the order met, and by name in inPaths; those past the bound are in over
	inPaths   map[string]int
	pathBytes int
}

type passedKey struct {
	file, field string
	sum         [sha256.Size]byte
}

// suspicion is how much a text looks like one that must not leave, the most first in a report.
type suspicion uint8

const (
	plain    suspicion = iota
	numbers            // it holds what may be a serial number
	likely             // it or its field has a word that a credential's name may have
	outright           // it or its field has a word that little but a credential is called by
)

type heldText struct {
	passedText
	by suspicion
}

// room is what is taken of a report's bounds.
type room struct {
	files map[string]int    // the texts of a file, the bodies counting as one
	of    map[[2]string]int // and of a field of one
	bytes int
}

func newRoom() room { return room{files: map[string]int{}, of: map[[2]string]int{}} }

// take takes a place for t. Where none is left it says whose bound that is: the field's, or with none named the file's.
func (r *room) take(t passedText) (full [2]string, ok bool) {
	of := [2]string{t.File, t.Field}
	if r.of[of] >= maxPassedOf {
		return of, false
	}
	if r.files[t.File] >= maxPassed || r.bytes+len(t.Text) > maxPassedBytes {
		return [2]string{t.File}, false
	}
	r.files[t.File]++
	r.of[of]++
	r.bytes += len(t.Text)
	return of, true
}

func newPassing() *passing {
	p := &passing{at: map[passedKey]int{}, over: map[[2]string]int{}, past: map[passedKey]bool{}, inPaths: map[string]int{},
		doubts: map[string]int{}}
	for i := range p.rooms {
		p.rooms[i] = newRoom()
	}
	return p
}

// tell takes the text v under a field of file, unless it is no free text.
func (p *passing) tell(file, field, v string) { p.tellOf(file, field, v, 1) }

// tellOf is tell of a text met n times.
func (p *passing) tellOf(file, field, v string, n int) {
	if p == nil || !freeForm(v) {
		return
	}
	k := passedKey{fileGroup(file), clip(field), sha256.Sum256([]byte(v))}
	if i, met := p.at[k]; met {
		p.held[i].Count += n
		return
	}
	t := passedText{k.file, k.field, strings.ToValidUTF8(v, "?"), len(v), n}
	by := suspicionOf(field, v)
	if full, ok := p.rooms[by].take(t); !ok {
		p.leave(full, k, by)
		return
	}
	p.at[k] = len(p.held)
	p.held = append(p.held, heldText{t, by})
}

// leave counts a text, once, that finds no place, under the field or the file whose bound is full.
func (p *passing) leave(full [2]string, k passedKey, by suspicion) {
	if p.past[k] {
		return
	}
	if len(p.past) < maxPast {
		p.past[k] = true
	}
	p.over[full]++
	if by >= likely {
		p.doubts[k.file]++
	}
}

// fileGroup is the name that a report gives the file of a text: one for all bodies.
func fileGroup(file string) string {
	if strings.HasPrefix(file, "bodies/") {
		return "bodies"
	} else if strings.HasPrefix(file, "trace/bodies/") {
		return "trace/bodies"
	}
	return file
}

// kept is what a report shows of the texts, the most suspicious first and each kind in the order met, and how many there are
// with those not shown. Of these a last entry of each field, with no text, or of a file, with no field, gives the number.
func (p *passing) kept() (list []passedText, all int) {
	shown, over := newRoom(), maps.Clone(p.over)
	p.hidden = maps.Clone(p.doubts)
	held := slices.Clone(p.held)
	slices.SortStableFunc(held, func(a, b heldText) int { return int(b.by) - int(a.by) })
	for _, t := range held {
		if full, ok := shown.take(t.passedText); ok {
			list = append(list, t.passedText)
		} else {
			over[full]++
			if t.by >= likely {
				p.hidden[t.File]++
			}
		}
	}
	all = len(list)
	for _, of := range slices.SortedFunc(maps.Keys(over), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		list = append(list, passedText{File: of[0], Field: of[1], Count: over[of]})
		all += over[of]
	}
	return list, all
}

// outrightWords are those of pairWords that are part of no common word: passed and key slot tell of no secret.
var outrightWords = []string{"password", "passwd", "passphrase", "passcode", "pwd", "secret", "community", "credential", "psk"}

// suspicionOf says how much the text v, under field, looks like a credential or a serial number. A credential is told by a word
// beside it alone: most texts of mixed characters are a part's or a machine's.
func suspicionOf(field, v string) suspicion {
	switch {
	case textpair.HasFold(v, outrightWords...), textpair.HasFold(field, outrightWords...):
		return outright
	case textpair.HasFold(v, pairWords...), textpair.HasFold(field, pairWords...):
		return likely
	case numbered(v):
		return numbers
	}
	return plain
}

// clip is the first bytes of a field's name, no rune cut.
func clip(name string) string {
	if len(name) <= maxPassedField {
		return name
	}
	return strings.ToValidUTF8(name[:maxPassedField], "")
}

// drawnName is a pseudonym of a name or an account, wherever it stands, with the port of a host.
var drawnName = regexp.MustCompile(`(?i)(?:(?:host|user)-[0-9a-f]{8}(?:\.invalid)?|dom-[0-9a-f]{8}\.invalid)(?::[0-9]{1,5}\b)?`)

// besideName says whether v holds a pseudonym of a name or an account and something beside it, which may tell the same machine
// however plain its words are: of gpu-build7.site.example with its domain replaced, the label is left.
func besideName(v string) bool {
	left := drawnName.ReplaceAllString(v, "")
	return left != v && strings.ContainsFunc(left, alphanumeric)
}

// A link's scheme says nothing beside its host's name, nor do the names of its path in the tree, which paths takes.
var (
	linkScheme = regexp.MustCompile(`(?i)https?://`)
	inTree     = regexp.MustCompile(treeRoot + `[^?# \t\r\n<>"';,]*`)
)

// labelLeft is besideName of v, and of each name in the paths of the links it holds, as paths passes over some.
func labelLeft(v string) bool {
	return besideName(linkScheme.ReplaceAllString(inTree.ReplaceAllString(v, " "), " ")) ||
		slices.ContainsFunc(inTree.FindAllString(v, -1), func(p string) bool {
			return slices.ContainsFunc(strings.Split(p, "/"), besideName)
		})
}

func alphanumeric(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// freeForm says whether v may hold what a person wrote or a machine is known by: it is no setting, link of the tree or
// pseudonym, and not made of the vocabulary's words and short numbers alone.
func freeForm(v string) bool {
	if rules.Setting(v) {
		return false
	}
	if drawnName.MatchString(v) {
		return besideName(v)
	}
	if rules.Phrase(v) && !holdsAddr(v) || credential.Marked(v) ||
		identity.UUID.Admits(v) && identity.UUID.Drawn(v) || identity.MAC.Admits(v) && identity.MAC.Drawn(v) ||
		!strings.ContainsFunc(v, alphanumeric) {
		return false
	}
	a, err := netip.ParseAddr(v)
	return err != nil || !identity.DrawnAddr(a) && !identity.Kept(a)
}

// holdsAddr says whether v holds an IPv4 address that is neither a pseudonym nor one that every machine may have.
func holdsAddr(v string) bool {
	return slices.ContainsFunc(dotted.FindAllString(v, -1), func(tok string) bool {
		a, err := netip.ParseAddr(tok)
		return err == nil && !identity.DrawnAddr(a) && !identity.Kept(a)
	})
}

// schemas are the properties whose values are of a schema, a registry.
var schemas = map[string]bool{"MessageId": true, "ReadingUnits": true, "SetPointUnits": true}

// readings are the properties whose values are what a sensor reads, a number written as a string.
var readings = map[string]bool{"MetricValue": true, "Reading": true}

// unreadAnnotation says whether member is an annotation whose value is the protocol's or a schema's: any but a resource's
// tag and those of a property, which may give its values.
func unreadAnnotation(member string) bool {
	_, term, ok := strings.Cut(member, "@")
	return ok && member != "@odata.etag" &&
		(strings.HasPrefix(member, "@") || term == "Redfish.Deprecated" ||
			strings.HasPrefix(term, "odata.") || strings.HasPrefix(term, "Message."))
}

// stamp is a run of digits, and of a date and a time written in one.
var stamp = regexp.MustCompile(`^[0-9]+T?[0-9]*Z?$`)

// plainTag says whether the entity tag v is made of a digest, a date, a number or base64, as a server makes one.
func plainTag(v string) bool {
	if besideName(v) {
		return false
	}
	for _, tok := range alnumRuns(strings.NewReplacer("W/", "", "gzip", "").Replace(v)) {
		switch {
		case hexDigits(tok), stamp.MatchString(tok), tok != strings.ToLower(tok) && tok != strings.ToUpper(tok):
		case !componentName(tok):
			return false
		}
	}
	return true
}

func hexDigits(v string) bool { return strings.Trim(v, "0123456789abcdefABCDEF") == "" }

// passes tells of the string v of a body, which no rule classes.
func (j *jsonScan) passes(js rules.Leaf, v string) {
	member := memberOf(js.Names, js.Index)
	switch {
	case j.s.opts.passed == nil || j.raw:
	case labelLeft(v):
		j.s.opts.passed.tell(j.file, member, v)
	case schemas[member] || unreadAnnotation(member),
		(member == "@odata.etag" || etagNames[strings.ToLower(member)]) && plainTag(v),
		readings[member] && number.MatchString(v):
	case len(js.Names) == 2 && js.Names[0] == "Attributes" && j.s.unlisted(j.file, js.Names[1], v) == "":
		// The registry lists it, so it is a setting.
	default:
		j.s.opts.passed.tell(j.file, member, v)
	}
}

// keeps tells of the string v of a body, which a keep rule names, unless it is plainly what its member promises.
func (j *jsonScan) keeps(js rules.Leaf, v string) {
	if j.s.opts.passed != nil && !j.raw && !j.s.plainly(promiseOf(js.Names, js.Index), v) {
		j.s.opts.passed.tell(j.file, memberOf(js.Names, js.Index), v)
	}
}

// schemaName is a member's name as a schema writes one.
var schemaName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)

// names tells of the name v of a member of a body where it may be of a machine and not of a schema, as in a map of units by
// their serial numbers. The names of BIOS attributes, and of a vendor under Oem, are the maker's.
func (j *jsonScan) names(js rules.Leaf, v string) {
	p, in := j.s.opts.passed, js.Names[:len(js.Names)-1]
	parent := memberOf(in, js.Index)
	switch {
	case p == nil || j.raw || !j.body, strings.ContainsAny(v, "@#"), parent == "Oem", len(in) == 1 && parent == "Attributes",
		schemaName.MatchString(v) && !numbered(v), componentName(v), j.known(v):
		return
	}
	p.tell(j.file, parent, v)
}

// numberNames are the words of a name whose number tells one machine or part from another.
var numberNames = map[string]bool{"asset": true, "badge": true, "building": true, "id": true, "identifier": true,
	"inventory": true, "location": true, "rack": true, "room": true, "serial": true, "site": true, "sn": true, "tag": true,
	"uid": true}

// longNumber is the digits from which a number under such a name is told: an id of a bus or a vendor has fewer.
const longNumber = 6

// numbers tells of the number raw of a body, which no rule classes, where its name says that it identifies.
func (j *jsonScan) numbers(js rules.Leaf, raw string) {
	member := memberOf(js.Names, js.Index)
	if j.s.opts.passed != nil && j.body && !j.raw && len(raw) >= longNumber && digitsOnly(raw) &&
		slices.ContainsFunc(rules.Words(member), func(w string) bool { return numberNames[w] }) {
		j.s.opts.passed.tell(j.file, member, raw)
	}
}

// plainHeaders are the headers whose values are of HTTP's own, lower case.
var plainHeaders = map[string]bool{"accept": true, "accept-encoding": true, "accept-language": true, "accept-ranges": true,
	"age": true, "allow": true, "cache-control": true, "connection": true, "content-encoding": true, "content-language": true,
	"content-length": true, "content-location": true, "content-security-policy": true, "content-type": true, "date": true,
	"expires": true, "keep-alive": true, "last-modified": true,
	"link": true, "location": true, "odata-maxversion": true, "odata-version": true, "permissions-policy": true, "pragma": true,
	"referrer-policy": true, "retry-after": true, "strict-transport-security": true, "transfer-encoding": true, "upgrade": true,
	"vary": true, "x-content-type-options": true, "x-frame-options": true, "x-xss-protection": true}

// header tells of the value v of a header in file, as the output holds it.
func (p *passing) header(file, name, v string) {
	low := strings.ToLower(name)
	switch {
	case labelLeft(v), (low == "location" || low == "content-location") && !strings.Contains(v, treeRoot):
		p.tell(file, name, v)
	case etagNames[low] && plainTag(v), plainHeaders[low], strings.HasPrefix(low, "access-control-"),
		strings.HasPrefix(low, "cross-origin-"):
	default:
		p.tell(file, name, v)
	}
}
