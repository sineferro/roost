// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

const (
	maxValues = 1 << 20
	// maxKeptValue is the most bytes of a kept member's value, as a model or a version, that another member may repeat.
	maxKeptValue = 128
	// maxValueBytes bounds the bytes of the values collected, which bounds the sweep's matcher.
	maxValueBytes = 16 << 20
	// maxMembers bounds the distinct member names collected.
	maxMembers  = 1 << 20
	sessionPath = "SessionService/Sessions/"
	typeEntry   = "LogEntry"
	typeEntries = "LogEntryCollection"
)

var errTooMany = errors.New("too many identifiers in the input")

// collector gathers every original of the input, in the order the input is read.
type collector struct {
	set       *rules.Set
	list      []identity.Original
	seen      map[identity.Original]bool
	fallbacks map[string]bool
	bytes     int
	names     names
	vocab     *dmtf.Names
	values    map[string]bool // lower-case strings that members of the vocabulary hold alone
	vendors   map[string]bool // lower-case OEM namespace names and Model values
	live      map[string]bool // the input's shapes outside its registries and schemas, by shapeKey
	oem       map[string]bool // the input's OEM namespace names
	named     map[string]bool // lower-case name and account originals a rule, a target or a URL gave
	// guessed says of each original of a body whether only the words of members' names say that it is one, and keptValues are
	// the short values of the members a rule keeps, lower case and without the blanks at their ends.
	guessed    map[identity.Original]bool
	keptValues map[string]bool
	// skus are the SKUs held back, each once, and products the texts of those that name a product.
	skus      []identity.Original
	skuSeen   map[identity.Original]bool
	products  map[string]bool
	bodies    map[int]*collected         // what the sweep must know of each body, by request; a trace's by place
	carried   map[identity.Original]bool // the originals an identity map flags as words
	carriedAt []int                      // where each line of an identity map stands in list
	// secrets are the strong credentials found, added once the input is read, unless one is protected: the segment
	// of a resource's path, an Id or a vocabulary member's value, which a sweep through the output would wreck.
	secrets   []string
	found     map[string]bool
	protected map[string]bool
	guarded   int // the bytes protected holds
	// pending and pendingBytes are the originals, and their bytes, held back in batches, not yet added.
	pending, pendingBytes int
	guards                *guards
	budget                *budget
	// classedAt is the offset of the last string of the body being read that a rule classed: its shapes are the rule's.
	classedAt int
	// sink, when set, holds what is added until its walk has read the rule's finds, so they come first.
	sink     *batch
	shapedAt map[identity.Original]int  // where each serial or session the shape scan gave stands in list
	shapedIP map[identity.Original]bool // the addresses only the shape scan collected
	*attrIndex
	// here and secretsAt are the placed and the passwords of the body being read, and beside what tells of its values.
	here      map[int][]identity.Original
	secretsAt map[int]bool
	beside    map[int]told
	// common are the passwords only a registry tells of that read as ordinary words or settings, lower case: each goes
	// too where a member named as a credential holds it alone, and nowhere else.
	common map[string]bool
	times  *moments // those a shift moves, nil for no shift
	// aliases are the written forms of the classed originals held as read.
	aliases map[identity.Original][]string
	// classedBy are the rules that classed each secret, one past what a report lists, so it can say there were more.
	classedBy map[identity.Original][]rules.Origin
}

// collected is what the collection tells the sweep of one body.
type collected struct {
	typ      string // its resource type
	verbatim bool   // it is a schema or registry document
	dropped  bool   // it is a log entry that truncation drops
	cleared  bool   // it is a log entry collection, which truncation empties
	// placed are the originals collected at each classed string, by offset, which the sweep must replace there.
	placed map[int][]identity.Original
	// passwords are the offsets of the values of the attributes a registry types Password, each redacted where it stands.
	passwords map[int]bool
	// given is what is told of the values that a registry gives of attributes, by offset.
	given map[int]collected
}

// of is the record of body i, for the collection to fill.
func (c *collector) of(i int) *collected {
	if c.bodies[i] == nil {
		c.bodies[i] = &collected{}
	}
	return c.bodies[i]
}

// about is what the collection tells of body i, nothing where it has no record.
func (c *collector) about(i int) collected {
	if b := c.bodies[i]; b != nil {
		return *b
	}
	return collected{}
}

// maxClassedBy bounds the rules a kept secret's finding names.
const maxClassedBy = 4

func newCollector(set *rules.Set, vocab *dmtf.Names) *collector {
	return &collector{set: set, vocab: vocab, values: map[string]bool{}, vendors: map[string]bool{}, live: map[string]bool{},
		oem: map[string]bool{}, named: map[string]bool{}, guessed: map[identity.Original]bool{}, keptValues: map[string]bool{},
		products: map[string]bool{}, skuSeen: map[identity.Original]bool{},
		seen: map[identity.Original]bool{}, fallbacks: map[string]bool{},
		names: names{all: map[string]bool{}}, bodies: map[int]*collected{},
		carried: map[identity.Original]bool{}, found: map[string]bool{},
		protected: map[string]bool{}, guards: newGuards(), budget: newBudget(),
		shapedAt: map[identity.Original]int{}, shapedIP: map[identity.Original]bool{},
		common:    map[string]bool{},
		attrIndex: newAttrIndex(),
		aliases:   map[identity.Original][]string{},
		classedBy: map[identity.Original][]rules.Origin{}}
}

// secret notes a credential, to be added when strong and once the input is read.
func (c *collector) secret(v string) { c.secretIf(v, strong(v, c.vocab)) }

// secretIf takes v as a secret when take says so.
func (c *collector) secretIf(v string, take bool) {
	for _, v := range []string{v, unpaddedSecret(v)} {
		if take && v != "" && !credential.Marked(v) && !c.found[v] {
			c.found[v] = true
			c.secrets = append(c.secrets, v)
		}
	}
}

// unpaddedSecret is the secret v without its padding, as other texts may hold it, looked for besides v, whose own the padding may
// be. One blank or byte 0xFF is taken for a part of the secret, and gives nothing.
func unpaddedSecret(v string) string {
	core := rules.Unpadded(v)
	if utf8.RuneCountInString(v)-utf8.RuneCountInString(core) == 1 && !strings.ContainsFunc(v, unicode.IsControl) {
		return ""
	}
	return core
}

// protect records a string a credential may not be swept as.
func (c *collector) protect(v string) error {
	v = strings.ToLower(v)
	if v == "" || c.protected[v] {
		return nil
	}
	if c.guarded += len(v); len(c.protected) >= maxMembers || c.guarded > maxValueBytes {
		return errTooMany
	}
	c.protected[v] = true
	return nil
}

func (c *collector) protectPath(v string) error {
	if !strings.HasPrefix(v, "/redfish/") {
		return nil
	}
	path, _, _ := strings.Cut(v, "#")
	path, _, _ = strings.Cut(path, "?")
	for seg := range strings.SplitSeq(path, "/") {
		if err := c.protect(seg); err != nil {
			return err
		}
	}
	return nil
}

// addSecrets adds the strong credentials found that nothing protects.
func (c *collector) addSecrets() error {
	for _, v := range c.secrets {
		low := strings.ToLower(v)
		if c.protected[low] || c.values[low] {
			continue
		}
		if err := c.add(identity.Original{Class: identity.Secret, Value: v}); err != nil {
			return err
		}
	}
	return nil
}

// sku holds a SKU back until addSKUs; product says that it is the part number or the model beside it too. One in a shape that the
// scan reports is taken for no product's.
func (c *collector) sku(o identity.Original, product bool) error {
	if product && len(scan.Matched(o.Value, false)) == 0 {
		c.products[productText(o.Value)] = true
	}
	if c.skuSeen[o] {
		return nil
	}
	if c.bytes += len(o.Value); len(c.skus) >= maxMembers || c.bytes > maxValueBytes {
		return errTooMany
	}
	c.skuSeen[o] = true
	c.skus = append(c.skus, o)
	return nil
}

// productText is the text of a SKU as two of them are compared.
func productText(v string) string { return strings.ToLower(strings.TrimSpace(v)) }

// addSKUs adds the SKUs once all else is read, but for those with a product's text that nothing else made an original. Where
// something did, they are added too: that original may be a word, which goes only where it stands, or have blanks at its ends.
func (c *collector) addSKUs() error {
	units := map[string]bool{}
	for _, o := range c.list {
		units[productText(o.Value)] = true
	}
	for _, o := range c.skus {
		if t := productText(o.Value); c.products[t] {
			if !units[t] {
				continue
			}
			o.Value = strings.TrimSpace(o.Value)
		}
		c.guessed[o] = false
		if err := c.add(o); err != nil {
			return err
		}
	}
	c.skus = nil
	return nil
}

func (c *collector) add(o identity.Original) error { return c.addFrom(o, false) }

// addFrom adds o, which the shape scan gave when shaped.
func (c *collector) addFrom(o identity.Original, shaped bool) error {
	if credential.Marked(o.Value) {
		return nil
	}
	if c.sink != nil {
		return c.sink.queue(c, o, shaped)
	}
	if c.seen[o] {
		if !shaped {
			delete(c.shapedIP, o)
		}
		return nil
	}
	twinned := facts.Twinned(o.Class)
	if twinned {
		// The form a rule gives a value wins over the shape scan's, whichever is read first; a carried form wins
		// over both.
		twin := o
		twin.Shaped = !o.Shaped
		if c.seen[twin] {
			if i, ok := c.shapedAt[twin]; ok && !o.Shaped {
				c.list[i], c.seen[o] = o, true
				delete(c.shapedAt, twin)
			}
			return nil
		}
	}
	c.seen[o] = true
	c.bytes += len(o.Value)
	if len(c.list) >= valueLimit || c.bytes > valueByteLimit {
		return errTooMany
	}
	c.list = append(c.list, o)
	if twinned && o.Shaped {
		c.shapedAt[o] = len(c.list) - 1
	}
	if o.Class != identity.IP {
		return nil
	}
	if shaped {
		c.shapedIP[o] = true
	}
	if a, _, mapped, ok := identity.ParseAddr(o.Value); ok && mapped {
		return c.addFrom(identity.Original{Class: identity.IP, Value: a.String()}, shaped)
	}
	return nil
}

// carry adds the originals of an identity map, first of all, so each draws as it did when the map was made.
func (c *collector) carry(lines []mapLine) error {
	for _, l := range lines {
		o := l.original()
		if !c.carriable(o) || c.seen[o] {
			return errInput
		}
		if l.Word {
			c.carried[o] = true
		}
		c.carriedAt = append(c.carriedAt, len(c.list))
		if err := c.add(o); err != nil {
			return err
		}
	}
	clear(c.shapedAt)
	return nil
}

// alias notes the written forms of a classed original held as read, its query values redacted: as written, percent-
// encoded and with no scheme, each of which the sweep replaces with the original's pseudonym.
func (c *collector) alias(o identity.Original, written string) error {
	read := o.Value
	for _, f := range []string{written, url.PathEscape(written), url.QueryEscape(written), noScheme(written), noScheme(read)} {
		if f == read || slices.Contains(c.aliases[o], f) {
			continue
		}
		if c.bytes += len(f); c.bytes > maxValueBytes {
			return errTooMany
		}
		c.aliases[o] = append(c.aliases[o], f)
	}
	return nil
}

// dropShapedIPv4 drops the IPv4 originals only the shape scan collected, which then stand as findings, and says
// whether there were any.
func (c *collector) dropShapedIPv4() bool {
	n := len(c.list)
	c.list = slices.DeleteFunc(c.list, func(o identity.Original) bool {
		a, _, _, ok := identity.ParseAddr(o.Value)
		return c.shapedIP[o] && ok && a.Is4()
	})
	return len(c.list) < n
}

// carriable says whether a map's original is one this run's collection could have made: of its class's shape and
// past the rules' guards.
func (c *collector) carriable(o identity.Original) bool {
	if !utf8.ValidString(o.Value) || c.set.Skip(o.Class, o.Value) && !c.short(o) {
		return false
	}
	return o.Class.Admits(o.Value)
}

// short says whether o is too short to sweep for, so that it goes only where it stands alone.
func (c *collector) short(o identity.Original) bool {
	return facts.Named(o.Class) && c.set.Short(o.Value)
}

func (c *collector) sessions(s string) error {
	for rest := s; ; {
		i := strings.Index(rest, sessionPath)
		if i < 0 {
			return nil
		}
		rest = rest[i+len(sessionPath):]
		id := rest
		if end := strings.IndexAny(rest, "/?#\"'<>;&,) \t\r\n\\"); end >= 0 {
			id = rest[:end]
		}
		if id != "" && !c.set.Skip(identity.Session, id) {
			if err := c.add(identity.Original{Class: identity.Session, Value: id}); err != nil {
				return err
			}
		}
	}
}

// batch is the originals added to a collector, in order, which it takes when flushed.
type batch struct {
	list []queued
	at   map[identity.Original]int // each original's place in list
}

type queued struct {
	o      identity.Original
	shaped bool
}

// valueLimit and valueByteLimit are the most originals and bytes of them a collector takes, which tests lower.
var (
	valueLimit     = maxValues
	valueByteLimit = maxValueBytes
)

// queue holds o back, unless the collector already has it, which add would pass over. An original held twice is held
// once, where it was first, as shaped only if every time was: that is what adding it each time leaves. Everything
// held, in every batch of a body and the documents in it, counts with what the collector holds against its bounds,
// so a run refuses as it would adding each at once.
func (b *batch) queue(c *collector, o identity.Original, shaped bool) error {
	if c.seen[o] {
		if !shaped {
			delete(c.shapedIP, o)
		}
		return nil
	}
	if i, ok := b.at[o]; ok {
		b.list[i].shaped = b.list[i].shaped && shaped
		return nil
	}
	if len(c.list)+c.pending >= valueLimit || c.bytes+c.pendingBytes+len(o.Value) > valueByteLimit {
		return errTooMany
	}
	if b.at == nil {
		b.at = map[identity.Original]int{}
	}
	b.at[o] = len(b.list)
	b.list = append(b.list, queued{o, shaped})
	c.pending, c.pendingBytes = c.pending+1, c.pendingBytes+len(o.Value)
	return nil
}

// flush adds what the batch holds, in the order it was queued.
func (c *collector) flush(b *batch) error {
	for _, q := range b.list {
		c.pending, c.pendingBytes = c.pending-1, c.pendingBytes-len(q.o.Value)
		if err := c.addFrom(q.o, q.shaped); err != nil {
			return err
		}
	}
	return nil
}

// addAt adds o, collected at offset at of the body being read, where the sweep must replace it; -1 is no place.
func (c *collector) addAt(o identity.Original, at int) error {
	if at >= 0 && c.here != nil {
		c.here[at] = append(c.here[at], o)
	}
	return c.add(o)
}
