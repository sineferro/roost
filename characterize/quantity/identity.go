// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"encoding/json/jsontext"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/redfish"
	"github.com/sineferro/roost/redfish/rfbody"
)

// fact is what a text says of a part or of a port.
type fact uint8

const (
	noFact fact = iota
	serialFact
	partNumberFact
	uuidFact
	macFact
	portFact  // the GUID of a port
	nodeFact  // the GUID of a card
	otherFact // an address or a GUID that is not known to be the port's or the card's own
	idFact    // the Id of a resource that may name a port
)

// The members that show each fact: those of a part, at the top of its resource or of a member of a legacy array, and those of
// what shows a port, by type, a list without the index.
var (
	partIdentity = regexp.MustCompile(`^(?:/(?:PowerSupplies|Assemblies)/[0-9]+)?/(?:SerialNumber|PartNumber|UUID)$`)
	partFacts    = map[string]fact{"SerialNumber": serialFact, "PartNumber": partNumberFact, "UUID": uuidFact}
	portFacts    = map[string]map[string]fact{
		"EthernetInterface": {"/Id": idFact, "/MACAddress": macFact, "/PermanentMACAddress": macFact},
		"NetworkDeviceFunction": {"/Id": idFact,
			"/Ethernet/MACAddress": macFact, "/Ethernet/PermanentMACAddress": macFact,
			"/InfiniBand/PortGUID": portFact, "/InfiniBand/PermanentPortGUID": portFact,
			"/InfiniBand/NodeGUID": nodeFact, "/InfiniBand/PermanentNodeGUID": nodeFact,
			"/InfiniBand/SystemGUID": otherFact, "/InfiniBand/PermanentSystemGUID": otherFact},
		"Port": {"/Id": idFact, "/Ethernet/AssociatedMACAddresses/": macFact, "/InfiniBand/AssociatedPortGUIDs/": portFact,
			"/InfiniBand/AssociatedNodeGUIDs/": otherFact, "/InfiniBand/AssociatedSystemGUIDs/": otherFact},
	}
)

// The resources that show a port: the functions and ports of a card, and the interfaces of a system.
var (
	cardFunction = regexp.MustCompile(`^(.+/NetworkAdapters/[^/]+)/NetworkDeviceFunctions/[^/]+$`)
	cardPort     = regexp.MustCompile(`^(.+/NetworkAdapters/[^/]+)/Ports/[^/]+$`)
	systemPort   = regexp.MustCompile(`^/redfish/v1/Systems/[^/]+/EthernetInterfaces/[^/]+$`)
)

// shown is a text that identifies a part or a port, or that names a port: where it stands, as the place of the resource or
// the member that holds it and a pointer from there, and the form of it in which equal ones are equal.
type shown struct {
	path, holder, member string
	fact                 fact
	value                string
}

func (s shown) at() string { return s.holder + s.member }

// text is what s shows, wherever it does.
func (s shown) text() text { return text{s.fact, s.value} }

type text struct {
	fact  fact
	value string
}

// Shown is what the bodies of a capture show of identities, but for placeholders.
type Shown []shown

// Places are the places of s that a row may bind an identity at.
func (s Shown) Places() []string {
	var out []string
	for _, t := range s {
		if t.fact != otherFact && t.fact != idFact {
			out = append(out, t.at())
		}
	}
	return out
}

// Bytes are about as many as s holds.
func (s Shown) Bytes() int {
	n := 0
	for _, t := range s {
		n += len(t.holder) + len(t.member) + len(t.value)
	}
	return n
}

// ShownIn is what the resources that describe a part, the functions and ports of network cards and the interfaces show. A body
// that does not read shows nothing.
func ShownIn(rs []Resource) Shown {
	var out Shown
	for _, r := range rs {
		typ := rfbody.TypeNamespace(r.Body)
		if !parts[typ] && portFacts[typ] == nil {
			continue
		}
		var of []shown
		err := rfbody.VisitScalars(r.Body, maxScalars, func(p []byte, kind byte, at redfish.Span) error {
			f := factAt(typ, string(p))
			if f == noFact || kind != '"' {
				return nil
			}
			written, err := jsontext.AppendUnquote(nil, r.Body[at.Start:at.End])
			if err != nil {
				return err
			}
			if value := f.value(string(written)); value != "" {
				cut := 0
				if parts[typ] {
					cut = strings.LastIndexByte(string(p), '/')
				}
				of = append(of, shown{r.Path, r.Path + "#" + string(p[:cut]), string(p[cut:]), f, value})
			}
			return nil
		})
		if err != nil {
			continue
		}
		first, several := map[fact]string{}, map[fact]bool{}
		for _, s := range of {
			step()
			if was, held := first[s.fact]; held && was != s.value {
				several[s.fact] = true
			}
			first[s.fact] = s.value
		}
		for _, s := range of {
			// A list holds what is only associated with the port as well, so one of several values is not known to be its own.
			if typ == "Port" && several[s.fact] {
				s.fact = otherFact
			}
			out = append(out, s)
		}
	}
	return out
}

// factAt is the fact that a pointer of a resource of a type shows.
func factAt(typ, p string) fact {
	last := p[strings.LastIndexByte(p, '/')+1:]
	if parts[typ] {
		if f := partFacts[last]; f != noFact && partIdentity.MatchString(p) {
			return f
		}
		return noFact
	}
	if strings.Trim(last, "0123456789") == "" {
		p = strings.TrimSuffix(p, last)
	}
	return portFacts[typ][p]
}

// value is the form of s in which equal ones are equal, "" for a placeholder and for what is no such fact.
func (f fact) value(s string) string {
	switch f {
	case serialFact, partNumberFact:
		if serial(s) && !even(s) {
			return s
		}
	case uuidFact:
		if identity.UUID.Admits(s) && !even(s) {
			return identity.Hex(s)
		}
	case macFact: // a group's address is no port's own
		if identity.MAC.Admits(s) && !even(s) && strings.IndexByte("13579bdfBDF", s[1]) < 0 {
			return identity.Hex(s)
		}
	case portFact, nodeFact, otherFact:
		if guidForm.MatchString(s) && !even(s) {
			return identity.Hex(unprefixed(s))
		}
	case idFact:
		return s
	}
	return ""
}

// guidForm is a GUID of 64 bits, as InfiniBand's are.
var guidForm = regexp.MustCompile(`^(?:(?:0[xX])?[0-9a-fA-F]{16}|[0-9a-fA-F]{4}(?:[:-][0-9a-fA-F]{4}){3}|` +
	`[0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){7}|[0-9a-fA-F]{2}(?:-[0-9a-fA-F]{2}){7})$`)

// unprefixed is s in lower case without the prefix of a hexadecimal number.
func unprefixed(s string) string { return strings.TrimPrefix(strings.ToLower(s), "0x") }

// bare is the letters and digits of s in lower case.
func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// even says whether the letters and digits of s are one repeated, as a placeholder's zeros are.
func even(s string) bool {
	b := bare(unprefixed(s))
	return b == "" || strings.Trim(b, b[:1]) == ""
}

// NamesPart says whether a row of rows may say whose a resource is, as one that binds an identity of a part to it does, by what
// is written in it alone. Has says which parts there are.
func NamesPart(rows []platform.StatedRow, has func(part string) bool) bool {
	return slices.ContainsFunc(rows, func(r platform.StatedRow) bool {
		member := r.At[strings.LastIndexByte(r.At, '/')+1:]
		if partFacts[member] == noFact && !strings.Contains(member, "{") {
			return false
		}
		k, _ := Source(r.Source).Key()
		part, ok := k.Identified()
		return ok && has(part) || strings.HasPrefix(r.Source, quantityPrefix) && strings.Contains(r.Source, "{")
	})
}

// Identities are the places of rs that show the identity of a part and that no row of rows binds, each with the key it shows,
// where that is certain. A row that binds an identity of a part to a resource, or to a member of a legacy array, says that it is
// the part's own; what else it shows there is the part's: its serial number, part number and UUID. The functions of a network
// card that is the part's own show the GUID of the card, where they agree on it, and the addresses of its ports. A key whose
// places show two values is left out, and so is an identity that another part shows as well, but a part number, which is the
// model's. T is the table of rs, has says which parts there are, and show gives what ShownIn does. No body is read, and
// show is not called, where no row names one of them.
func Identities(rs []Resource, show func() Shown, t Table, rows []platform.StatedRow,
	has func(part string) bool) map[string]statekey.Key {
	if !NamesPart(rows, has) {
		return nil
	}
	x := &identities{bound: sources(rs, rows), owner: map[string]string{}, keys: map[statekey.Key][]shown{},
		not: map[statekey.Key]bool{}, by: map[text][]shown{}, owners: map[text]string{}, serials: map[string][]string{}}
	for at, r := range x.bound {
		k, _ := r.Source.Key()
		part, ok := k.Identified()
		path, pointer, _ := strings.Cut(at, "#")
		if !ok || !has(part) || !partIdentity.MatchString(pointer) {
			continue
		}
		holder := path + "#" + pointer[:strings.LastIndexByte(pointer, '/')]
		if was, held := x.owner[holder]; held && was != part {
			part = "" // rows that disagree say nothing
		}
		x.owner[holder] = part
	}
	if len(x.owner) == 0 {
		return nil
	}
	x.shown = show()
	x.ofParts(t)
	cards := map[string][]shown{} // what the functions and ports of cards show, by path
	for _, s := range x.shown {
		if cardOf(s.path) != "" {
			cards[s.path] = append(cards[s.path], s)
			x.by[s.text()] = append(x.by[s.text()], s)
		}
	}
	x.ofCards(cards)
	x.ofPorts(cards)
	return x.certain()
}

// identities is what Identities works on.
type identities struct {
	bound map[string]StatedRow
	shown Shown
	owner map[string]string // the part whose own a holder is, "" for a holder that rows give to two
	by    map[text][]shown  // what the functions and ports of cards show, by what it is
	// owners are what ownerOf gave, since what a broken controller shows everywhere is asked of as often.
	owners map[text]string
	// serials are the letters and digits of the serial numbers that each part's own resources show.
	serials map[string][]string
	keys    map[statekey.Key][]shown // what shows each key
	not     map[statekey.Key]bool    // the keys that are not certain
}

// ofParts gives each part what its own resources show.
func (x *identities) ofParts(t Table) {
	joined := map[string]string{} // the quantity of each serial number, by its place
	for _, q := range t.Quantities {
		for _, p := range q.Places {
			if p.Rule == IdentityRule {
				joined[p.Path+"#"+p.Pointer] = q.ID()
			}
		}
	}
	serials := map[string]string{} // that quantity, by the holder that shows it
	holders := map[text][]string{}
	for _, s := range x.shown {
		if s.fact == serialFact {
			serials[s.holder] = joined[s.at()]
		}
		holders[s.text()] = append(holders[s.text()], s.holder)
	}
	named := map[fact]func(string) statekey.Key{serialFact: statekey.Serial, partNumberFact: statekey.PartNumber,
		uuidFact: statekey.UUID}
	for _, s := range x.shown {
		part := x.owner[s.holder]
		if part == "" || named[s.fact] == nil { // a row may give a part an interface or a function too
			continue
		}
		if s.fact == serialFact {
			x.serials[part] = append(x.serials[part], bare(s.value))
		}
		k := named[s.fact](part)
		x.keys[k] = append(x.keys[k], s)
		if s.fact != partNumberFact && slices.ContainsFunc(holders[s.text()], func(h string) bool {
			owner, owned := x.owner[h]
			// A resource that shows the part's serial number is another view of it.
			return owner != part && (owned || serials[h] == "" || serials[h] != serials[s.holder])
		}) {
			x.not[k] = true
		}
	}
}

// cardOf is the path of the card whose function or port is at path, "" for a path of neither.
func cardOf(path string) string {
	for _, form := range []*regexp.Regexp{cardFunction, cardPort} {
		if m := form.FindStringSubmatch(path); m != nil {
			return m[1]
		}
	}
	return ""
}

// ownerOf is the part whose own every card is that a function or port of shows t; "" for none, or for more than one.
func (x *identities) ownerOf(t text) string {
	if part, ok := x.owners[t]; ok {
		return part
	}
	part := ""
	for i, s := range x.by[t] {
		step()
		owner := x.owner[cardOf(s.path)+"#"]
		if i > 0 && owner != part {
			part = ""
			break
		}
		part = owner
	}
	x.owners[t] = part
	return part
}

// inUse is what a resource, by what it shows, shows of f: what is in use before what is permanent.
func inUse(of []shown, f fact) (first shown, ok bool) {
	for _, s := range of {
		if s.fact == f && (!ok || strings.Contains(first.member, "/Permanent")) {
			first, ok = s, true
		}
	}
	return first, ok
}

// showing is what of shows of t.
func showing(of []shown, t text) (out []shown) {
	for _, s := range of {
		if s.text() == t {
			out = append(out, s)
		}
	}
	return out
}

// ofCards gives each part the GUID of the card that is its own.
func (x *identities) ofCards(cards map[string][]shown) {
	for at, of := range cards {
		part := x.owner[cardOf(at)+"#"]
		guid, ok := inUse(of, nodeFact)
		if part == "" || !ok {
			continue
		}
		k := statekey.NodeGUID(part)
		x.keys[k] = append(x.keys[k], showing(of, guid.text())...)
		x.not[k] = x.not[k] || x.ownerOf(guid.text()) != part
	}
}

// port is a network port of a part: what the functions and ports of cards show of its address and its GUIDs, all else that they
// show, and what gives it its name. Interfaces that have one address in use are ports that no address tells apart: they are one
// port of several faces, so that what the card shows is held once.
type port struct {
	part            string
	macs, guids, of []shown
	faces           []face
}

// face is what a port has its name of, all that the resource that holds it shows, and what an interface shows of the address.
type face struct {
	by       shown
	macs, of []shown
}

// add gives p what a function or a port of a card shows of it.
func (p *port) add(of []shown) {
	step()
	p.of = append(p.of, of...)
	if guid, ok := inUse(of, portFact); ok {
		p.guids = append(p.guids, showing(of, guid.text())...)
	}
}

// ofPorts gives each part the addresses and GUIDs of its ports, those that an interface names before the others: a name that is
// taken is not given again.
func (x *identities) ofPorts(cards map[string][]shown) {
	taken := map[statekey.Key]int{}
	for i, ports := range x.portsOf(cards) {
		claims := map[text]int{} // the ports that a GUID has
		paths := map[string]int{}
		for _, p := range ports {
			for t := range textsOf(p.guids) {
				claims[t] += len(p.faces)
			}
			for at := range pathsOf(p.of) {
				paths[at] += len(p.faces)
			}
		}
		for _, p := range ports {
			own := pathsOf(p.of)
			noMAC := len(p.faces) > 1 || slices.ContainsFunc(p.macs, func(s shown) bool { return paths[s.path] > 1 })
			for t := range textsOf(p.macs) {
				noMAC = noMAC || slices.ContainsFunc(x.by[t], func(o shown) bool { step(); return !own[o.path] })
			}
			noGUID := false
			for t := range textsOf(p.guids) {
				noGUID = noGUID || claims[t] > 1 || x.ownerOf(t) != p.part
			}
			nameOf := x.namer(p)
			for _, f := range p.faces {
				name, ok := nameOf(f)
				if !ok {
					continue
				}
				mac, guid := statekey.MAC(p.part, name), statekey.GUID(p.part, name)
				if was, held := taken[mac]; held {
					if was == i { // as interfaces of two systems that have one Id
						x.not[mac], x.not[guid] = true, true
					}
					continue
				}
				taken[mac] = i
				x.not[mac], x.not[guid] = noMAC, noGUID
				if len(p.faces) == 1 { // nothing is certain of the others
					x.keys[mac], x.keys[guid] = slices.Concat(p.macs, f.macs), p.guids
				}
			}
		}
	}
}

// portsOf are the ports of parts: those that an interface of a system names, and those that no interface shows, which the
// function of the card that shows the GUID names, or the card's port where no function of the part shows any.
func (x *identities) portsOf(cards map[string][]shown) (ports [2][]port) {
	interfaces := map[string][]shown{}
	seen := map[string]bool{} // the addresses that an interface shows, a controller's own too
	for _, s := range x.shown {
		if s.fact == macFact && cardOf(s.path) == "" {
			seen[s.value] = true
		}
		if systemPort.MatchString(s.path) {
			interfaces[s.path] = append(interfaces[s.path], s)
		}
	}
	byMAC := map[text][]face{}
	for _, of := range interfaces {
		if mac, ok := inUse(of, macFact); ok {
			byMAC[mac.text()] = append(byMAC[mac.text()], face{mac, showing(of, mac.text()), of})
		}
	}
	for mac, faces := range byMAC {
		p := port{part: x.ownerOf(mac), macs: x.by[mac], faces: faces}
		if p.part == "" {
			continue
		}
		for at := range pathsOf(p.macs) {
			p.add(cards[at])
		}
		ports[0] = append(ports[0], p)
	}
	byGUID := map[text][]string{}
	functioned := map[string]bool{} // the parts of which a function shows a port
	for _, at := range slices.Sorted(maps.Keys(cards)) {
		if cardFunction.MatchString(at) && slices.ContainsFunc(cards[at], func(s shown) bool {
			return s.fact == macFact || s.fact == portFact
		}) {
			functioned[x.owner[cardOf(at)+"#"]] = true
		}
		if guid, ok := inUse(cards[at], portFact); ok {
			byGUID[guid.text()] = append(byGUID[guid.text()], at)
		}
	}
	for guid, of := range byGUID {
		p := port{part: x.ownerOf(guid)}
		for _, at := range of {
			p.add(cards[at])
			if mac, ok := inUse(cards[at], macFact); ok {
				p.macs = append(p.macs, showing(cards[at], mac.text())...)
			}
		}
		if p.part == "" || slices.ContainsFunc(p.of, func(s shown) bool { return seen[s.value] }) {
			continue
		}
		// The sanitizer gives two spellings of a GUID two pseudonyms, so a port and a function that differ may still be one.
		naming := of
		if functioned[p.part] {
			naming = slices.DeleteFunc(slices.Clone(of), func(at string) bool { return !cardFunction.MatchString(at) })
		}
		if len(naming) == 0 || slices.ContainsFunc(naming, func(at string) bool {
			return path.Base(at) != path.Base(naming[0])
		}) {
			continue
		}
		by, _ := inUse(cards[naming[0]], portFact)
		p.faces = []face{{by: by, of: cards[naming[0]]}}
		ports[1] = append(ports[1], p)
	}
	return ports
}

func pathsOf(of []shown) map[string]bool {
	out := map[string]bool{}
	for _, s := range of {
		out[s.path] = true
	}
	return out
}

func textsOf(of []shown) map[text]bool {
	out := map[text]bool{}
	for _, s := range of {
		out[s.text()] = true
	}
	return out
}

// namer gives the name of p by a face of it: the one that rows give what shows it, or else the Id of the resource that names it,
// where that is the last segment of its path and a key may hold it. One made of an address, a GUID or a serial number is one
// unit's, and names no port of a platform.
func (x *identities) namer(p port) func(face) (string, bool) {
	// rowed are the names that rows give of, and whether none binds by to what is no port's.
	rowed := func(by shown, of ...shown) (names []string, ok bool) {
		for _, s := range of {
			step()
			if r, bound := x.bound[s.at()]; bound {
				k, _ := r.Source.Key()
				name, ported := portOf(k, p.part)
				if !ported && s.at() == by.at() {
					return nil, false
				}
				if ported {
					names = append(names, name)
				}
			}
		}
		return names, true
	}
	names, free := rowed(p.faces[0].by, slices.Concat(p.macs, p.guids)...)
	slices.Sort(names)
	names = slices.Compact(names)
	units := unitsOf(p.of)
	return func(f face) (string, bool) {
		own, ok := rowed(f.by, f.macs...)
		if !free || !ok {
			return "", false
		}
		if given := slices.Concat(names, own); len(given) > 0 {
			return given[0], !slices.ContainsFunc(given, func(n string) bool { return n != given[0] })
		}
		name := path.Base(f.by.path)
		digits, letters := identity.Hex(name), bare(name)
		return name, statekey.IsHoleText(name) && !units.in(digits) && !unitsOf(f.of).in(digits) &&
			!slices.ContainsFunc(f.of, func(s shown) bool { return s.fact == idFact && s.value != name }) &&
			!slices.ContainsFunc(x.serials[p.part], func(serial string) bool { return strings.Contains(letters, serial) })
	}
}

// units are addresses and GUIDs, each one unit's, by their length.
type units map[int]map[string]bool

func unitsOf(of []shown) units {
	u := units{}
	for _, s := range of {
		if n := len(s.value); s.fact != idFact {
			if u[n] == nil {
				u[n] = map[string]bool{}
			}
			u[n][s.value] = true
		}
	}
	return u
}

// in says whether digits hold one of u.
func (u units) in(digits string) bool {
	for n, values := range u {
		for end := n; end <= len(digits); end++ {
			if values[digits[end-n:end]] {
				return true
			}
		}
	}
	return false
}

// portOf is the port of part that k names the address or the GUID of.
func portOf(k statekey.Key, part string) (string, bool) {
	if _, ok := k.Identified(); !ok {
		return "", false
	}
	if name, ok := strings.CutPrefix(string(k), string(statekey.MAC(part, ""))); ok {
		return name, true
	}
	return strings.CutPrefix(string(k), string(statekey.GUID(part, "")))
}

// certain is the places to bind, of the keys whose places all show one value, those that rows bind already among them.
func (x *identities) certain() map[string]statekey.Key {
	for _, r := range x.bound {
		k, _ := r.Source.Key()
		of := x.keys[k]
		if len(of) == 0 || slices.ContainsFunc(of, func(s shown) bool { return s.fact.value(r.Captured.Text) == s.value }) {
			continue
		}
		x.not[k] = true
		part, _ := k.Identified()
		if name, ok := portOf(k, part); ok { // the name is another port's
			x.not[statekey.MAC(part, name)], x.not[statekey.GUID(part, name)] = true, true
		}
	}
	out := map[string]statekey.Key{}
	for k, of := range x.keys {
		if x.not[k] || slices.ContainsFunc(of, func(s shown) bool { return s.value != of[0].value }) {
			continue
		}
		for _, s := range of {
			if _, bound := x.bound[s.at()]; !bound {
				out[s.at()] = k
			}
		}
	}
	return out
}
