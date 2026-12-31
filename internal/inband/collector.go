// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"encoding/hex"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

// Collector gathers the originals of a machine's files.
type Collector struct {
	// Placeholder says whether a text stands where an identifier would, and is none.
	Placeholder func(string) bool
	seen        map[identity.Original]bool
	list        []identity.Original
	// These are looked at once every MAC address is known.
	ids     []string // numbers of 64 bits whose form tells of a MAC address in them, if there is one
	bareIDs []string // those written bare or in halves, which may be digits of anything
	serials []string // serial numbers of as many digits as those have
}

// Add reads a file.
func (c *Collector) Add(tool Tool, data []byte) error {
	return split(tool, data, func(p part) {
		if p.kind == fixed {
			return
		}
		v := valueOf(p, data)
		if p.kind == field && !placeholder(c.Placeholder, p.class, v) && c.field(p.class, v) {
			return
		}
		if p.kind.isText() {
			for _, l := range looseIn(v, p.kind != public, c.Placeholder) {
				if l.serial && distinct(v[l.at:l.end]) {
					c.field(identity.Serial, v[l.at:l.end])
				}
			}
		}
		for _, s := range shapesIn(v) {
			// Of four numbers with dots that a vendor wrote as it liked, none is drawn: an address made of a version looks true.
			if p.kind.own(v, s) || p.kind == unsure && dotted(v, s) {
				continue
			}
			c.shape(v, s)
		}
	})
}

// field adds the original that the value of a field is, and says whether that is all there is to it.
func (c *Collector) field(class identity.Class, v string) bool {
	s, ok := whole(v)
	if class == identity.Serial && ok && (s.form == formMAC || s.form == formID64) && !s.grouped(v) {
		c.serials = append(c.serials, v)
		return true
	}
	if class == identity.MAC && ok && s.form == formMAC {
		c.add(identity.Original{Class: identity.MAC, Value: s.digits})
	}
	if !ok {
		c.named(class, v)
	}
	return false
}

// named adds the original of a field that has no shape. A field of a class that has one holds none.
func (c *Collector) named(class identity.Class, v string) {
	if alnums(v) == 0 || strings.Contains(v, "@") { // no name of a machine's or an interface's
		return
	}
	switch class {
	case identity.Serial:
		// A shorter one is redacted: too few others have its shape for one to be drawn, and it says little.
		if alnums(canon(v)) < minSerial {
			return
		}
		c.add(identity.Original{Class: class, Value: v})
	case identity.Name:
		if host, domain, ok := fullName(v); ok {
			c.add(identity.Original{Class: class, Value: domain, Domain: true})
			v = host
		}
		c.add(identity.Original{Class: class, Value: v})
	}
}

// minSerial is the least letters and digits of a serial number that is drawn for.
const minSerial = 4

func alnums(v string) int {
	n := 0
	for i := range len(v) {
		if alnum(v[i]) {
			n++
		}
	}
	return n
}

func (c *Collector) shape(v string, s shape) {
	switch s.form {
	case formMAC:
		// Twelve digits alone may be any number, of which a MAC address's pseudonym would keep the first six.
		if s.grouped(v) {
			c.add(identity.Original{Class: identity.MAC, Value: s.digits})
		}
	case formUUID:
		c.add(identity.Original{Class: identity.UUID, Value: s.digits})
	case formID64:
		if s.grouped(v) {
			c.ids = append(c.ids, s.digits)
		} else {
			c.bareIDs = append(c.bareIDs, s.digits)
		}
	case formPort:
		c.ids = append(c.ids, s.digits[24:])
	case formIP:
		if a, _, _, ok := identity.ParseAddr(address(v[s.at:s.end])); ok && !identity.Kept(a) {
			if b := a.As16(); a.Is6() && b[11] == 0xff && b[12] == 0xfe {
				c.ids = append(c.ids, hex.EncodeToString(b[8:]))
			}
			c.add(identity.Original{Class: identity.IP, Value: a.String()})
		}
	}
}

func (c *Collector) add(o identity.Original) {
	if c.seen == nil {
		c.seen = map[identity.Original]bool{}
	}
	key := o
	if o.Class == identity.Serial {
		key.Value = canon(o.Value)
	}
	if !c.seen[key] {
		c.seen[key] = true
		c.list = append(c.list, o)
	}
}

// canon is a serial number as one tool and another write it alike: in lower case, and with no 0x before its digits.
func canon(v string) string {
	v = lower(v)
	if d, ok := strings.CutPrefix(v, "0x"); ok && d != "" && hwid.Hex(d) == d {
		return d
	}
	return v
}

// Originals are what a pseudonym is to be drawn for, once every file is read: MAC addresses, UUIDs and IP addresses in one
// notation, and serial numbers and names as written. A shaped serial number is one of 64 bits that holds no MAC address.
func (c *Collector) Originals() []identity.Original {
	for _, id := range c.ids {
		if mac, _, ok := macIn(id, c.known); ok {
			c.add(identity.Original{Class: identity.MAC, Value: mac})
		} else {
			c.add(identity.Original{Class: identity.Serial, Value: id, Shaped: true})
		}
	}
	for _, id := range c.bareIDs {
		if mac, _, ok := macIn(id, c.known); !ok || !c.known(mac) {
			c.add(identity.Original{Class: identity.Serial, Value: id, Shaped: true})
		}
	}
	for _, v := range c.serials {
		mac := hwid.Hex(v)
		if len(mac) == 16 {
			mac, _, _ = macIn(mac, c.known)
		}
		if !c.known(mac) {
			c.add(identity.Original{Class: identity.Serial, Value: v})
		}
	}
	c.ids, c.bareIDs, c.serials = nil, nil, nil
	return c.list
}

func (c *Collector) known(mac string) bool {
	return c.seen[identity.Original{Class: identity.MAC, Value: mac}]
}
