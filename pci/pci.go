// SPDX-License-Identifier: BSD-3-Clause

package pci

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// ErrText refuses a text that is not in the form of its type.
var ErrText = errors.New("is not in its form")

// Function is one PCI function as the operating system sees it. A field that is nil was not said by what was read, which
// is never the same as a zero: a source that says there is none gives the value that says so.
type Function struct {
	Address Address `yaml:"address"`
	// Root is the root bus it is below, where Parent does not lead to it. On another bus than the root's, the function is
	// behind a bridge that is not known, or behind none: a virtual function of an endpoint of the root complex may be on the
	// next bus, which no bridge leads to.
	Root *Bus `yaml:"root,omitempty"`
	// Parent is the bridge it is behind.
	Parent *Address `yaml:"parent,omitempty"`
	// Secondary is a bridge's bus on its far side, 00 where none is configured.
	Secondary *Byte  `yaml:"bus,omitempty"`
	ID        *ID    `yaml:"id,omitempty"`
	Class     *Class `yaml:"class,omitempty"`
	// Subsystem is 0000:0000 where the function has none.
	Subsystem *ID   `yaml:"subsystem,omitempty"`
	Revision  *Byte `yaml:"revision,omitempty"`
	NUMA      *Node `yaml:"numa,omitempty"`
	// Link is the link as trained, and MaxLink what the function is capable of.
	Link    *Link `yaml:"link,omitempty"`
	MaxLink *Link `yaml:"maxLink,omitempty"`
}

// Link is a PCI Express link: its lanes, 0 where it is down, and its speed, empty where the source does not know it.
type Link struct {
	Speed Speed `yaml:"speed,omitempty"`
	Width int   `yaml:"width"`
}

// maxWidth is the most lanes that a link's registers can tell of.
const maxWidth = 63

// linkOf is the link that a source shows by its speed, unknown where that is empty, and its lanes, and whether that is one.
// It is nil where nothing is known of it: both were read as all ones.
func linkOf(speed string, width int) (*Link, bool) {
	switch {
	case speed == "" && width == maxWidth:
		return nil, true
	case width > maxWidth:
		return nil, false
	case speed == "" || width == 0:
		return &Link{Width: width}, true // a link that is down has no speed, whatever its register holds
	}
	s := text[Speed](speed)
	if s == nil {
		return nil, false
	}
	return &Link{*s, width}, true
}

// Address is where a function is: 0000:00:00.0 in hexadecimal, the domain of four digits or more.
type Address struct {
	Domain                uint32
	Bus, Device, Function uint8
}

// Bus is a bus of a domain, as 0000:00.
type Bus struct {
	Domain uint32
	Number uint8
}

// ID is a vendor and a device, as 1234:abcd.
type ID struct{ Vendor, Device uint16 }

// Class is the base class, the subclass and the programming interface, as 060400.
type Class uint32

// Byte is a number of two hexadecimal digits.
type Byte uint8

// Node is a NUMA node, or NoNode, written none.
type Node int

// NoNode is where the kernel knows no node of a function.
const NoNode Node = -1

// maxNode is the highest NUMA node there can be: the kernel numbers at most 1024.
const maxNode = 1023

// Speed is a link's transfer rate, as 2.5GT/s or 32GT/s.
type Speed string

const addressForm = `([0-9a-f]{4,8}):([0-9a-f]{2}):([01][0-9a-f])\.([0-7])`

var (
	addressText = regexp.MustCompile(`^` + addressForm + `$`)
	busText     = regexp.MustCompile(`^([0-9a-f]{4,8}):([0-9a-f]{2})$`)
	idText      = regexp.MustCompile(`^([0-9a-f]{4}):([0-9a-f]{4})$`)
	classText   = regexp.MustCompile(`^([0-9a-f]{6})$`)
	byteText    = regexp.MustCompile(`^([0-9a-f]{2})$`)
	speedText   = regexp.MustCompile(`^[1-9][0-9]{0,3}(\.[1-9])?GT/s$`)
)

// fields are the numbers that re finds in text, in digits, nil where text is not in its form.
func fields(re *regexp.Regexp, text []byte) []string {
	m := re.FindStringSubmatch(string(text))
	if m == nil {
		return nil
	}
	return m[1:]
}

// hex8, hex16 and hex32 are the number of hexadecimal digits that the forms above let through, which it always holds.
func hex8(digits string) uint8 {
	n, _ := strconv.ParseUint(digits, 16, 8)
	return uint8(n)
}

func hex16(digits string) uint16 {
	n, _ := strconv.ParseUint(digits, 16, 16)
	return uint16(n)
}

func hex32(digits string) uint32 {
	n, _ := strconv.ParseUint(digits, 16, 32)
	return uint32(n)
}

func (a *Address) UnmarshalText(text []byte) error {
	n := fields(addressText, text)
	if n == nil {
		return ErrText
	}
	*a = Address{hex32(n[0]), hex8(n[1]), hex8(n[2]), hex8(n[3])}
	if a.String() != string(text) {
		return ErrText // a domain with zeros before its four digits
	}
	return nil
}

func (b *Bus) UnmarshalText(text []byte) error {
	n := fields(busText, text)
	if n == nil {
		return ErrText
	}
	*b = Bus{hex32(n[0]), hex8(n[1])}
	if b.String() != string(text) {
		return ErrText
	}
	return nil
}

func (i *ID) UnmarshalText(text []byte) error {
	n := fields(idText, text)
	if n == nil {
		return ErrText
	}
	*i = ID{hex16(n[0]), hex16(n[1])}
	return nil
}

func (c *Class) UnmarshalText(text []byte) error {
	n := fields(classText, text)
	if n == nil {
		return ErrText
	}
	*c = Class(hex32(n[0]))
	return nil
}

func (b *Byte) UnmarshalText(text []byte) error {
	n := fields(byteText, text)
	if n == nil {
		return ErrText
	}
	*b = Byte(hex8(n[0]))
	return nil
}

func (s *Speed) UnmarshalText(text []byte) error {
	if !speedText.Match(text) {
		return ErrText
	}
	*s = Speed(text)
	return nil
}

func (n *Node) UnmarshalText(text []byte) error {
	if string(text) == noNode {
		*n = NoNode
		return nil
	}
	v, ok := decimal(string(text), maxNode)
	if !ok {
		return ErrText
	}
	*n = Node(v)
	return nil
}

// decimal is a number from 0 to most, written with no sign and no zero before it.
func decimal(s string, most int) (int, bool) {
	v, err := strconv.Atoi(s)
	return v, err == nil && v >= 0 && v <= most && strconv.Itoa(v) == s
}

const noNode = "none"

// MarshalYAML writes a node as a number, not as a text that needs quotes.
func (n Node) MarshalYAML() (any, error) {
	if n == NoNode {
		return noNode, nil
	}
	return int(n), nil
}

func (a Address) String() string {
	return fmt.Sprintf("%04x:%02x:%02x.%x", a.Domain, a.Bus, a.Device, a.Function)
}
func (b Bus) String() string   { return fmt.Sprintf("%04x:%02x", b.Domain, b.Number) }
func (i ID) String() string    { return fmt.Sprintf("%04x:%04x", i.Vendor, i.Device) }
func (c Class) String() string { return fmt.Sprintf("%06x", uint32(c)) }
func (b Byte) String() string  { return fmt.Sprintf("%02x", uint8(b)) }

func (a Address) MarshalText() ([]byte, error) { return []byte(a.String()), nil }
func (b Bus) MarshalText() ([]byte, error)     { return []byte(b.String()), nil }
func (i ID) MarshalText() ([]byte, error)      { return []byte(i.String()), nil }
func (c Class) MarshalText() ([]byte, error)   { return []byte(c.String()), nil }
func (b Byte) MarshalText() ([]byte, error)    { return []byte(b.String()), nil }

// On is the bus the function is on.
func (a Address) On() Bus { return Bus{a.Domain, a.Bus} }

// Compare orders addresses by domain, bus, device and function.
func (a Address) Compare(b Address) int {
	return cmp.Or(cmp.Compare(a.Domain, b.Domain), cmp.Compare(a.Bus, b.Bus), cmp.Compare(a.Device, b.Device),
		cmp.Compare(a.Function, b.Function))
}

// Bridge says whether the class is that of a bridge to another PCI bus, a semi-transparent one included.
func (c Class) Bridge() bool { return c>>8 == 0x0604 || c>>8 == 0x0609 }
