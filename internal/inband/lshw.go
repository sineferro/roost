// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/sineferro/roost/identity"
)

// lshwNode are the members of a node, configuration's of what lshw knows of its settings.
var (
	lshwNode = map[string]rule{
		"id": {kind: text}, "class": {kind: text}, "claimed": {kind: text}, "disabled": {kind: text}, "handle": {kind: text},
		"description": {kind: text}, "product": {kind: text}, "vendor": {kind: text}, "physid": {kind: text},
		"businfo": {kind: text}, "logicalname": {kind: text}, "dev": {kind: text}, "version": {kind: version},
		"date": {kind: text}, "serial": {field, identity.Serial}, "slot": {kind: text}, "units": {kind: text},
		"subproduct": {kind: text}, "subvendor": {kind: text},
		"size": {kind: fixed}, "capacity": {kind: fixed}, "clock": {kind: fixed}, "width": {kind: fixed},
	}
	lshwSettings = map[string]rule{
		"driver": {kind: text}, "driverversion": {kind: version}, "firmware": {kind: version}, "latency": {kind: text},
		"link": {kind: text}, "multicast": {kind: text}, "broadcast": {kind: text}, "promiscuous": {kind: text},
		"autonegotiation": {kind: text}, "duplex": {kind: text}, "port": {kind: text}, "speed": {kind: text},
		"boot": {kind: text}, "chassis": {kind: text}, "family": {kind: text}, "sku": {kind: text}, "cores": {kind: text},
		"enabledcores": {kind: text}, "threads": {kind: text}, "microcode": {kind: text}, "ansiversion": {kind: text},
		"logicalsectorsize": {kind: text}, "sectorsize": {kind: text}, "module": {kind: text}, "state": {kind: text},
		"filesystem": {kind: text}, "mount.fstype": {kind: text}, "depth": {kind: text}, "resolution": {kind: text},
		"mingnt": {kind: text}, "maxlatency": {kind: text}, "maxpower": {kind: text}, "level": {kind: text},
		"wireless": {kind: text}, "administrator_password": {kind: text}, "frontpanel_password": {kind: text},
		"keyboard_password": {kind: text}, "power-on_password": {kind: text}, "slave": {kind: text}, "master": {kind: text},
		"emulated": {kind: text}, "clustersize": {kind: text}, "errordetection": {kind: text},
		"FATs": {kind: text}, "slots": {kind: text}, "voltage": {kind: text}, "pagesize": {kind: text}, "mode": {kind: text},
		"visual": {kind: text}, "xres": {kind: text}, "yres": {kind: text},
		"uuid": {field, identity.UUID}, "guid": {field, identity.UUID}, "ip": {field, identity.IP},
		"remoteip": {field, identity.IP}, "signature": {field, identity.Serial},
		"serial": {field, identity.Serial}, "wwid": {kind: unsure}, "nqn": {kind: unsure}, "subsysnqn": {kind: unsure},
		"label": {kind: unsure}, "name": {kind: unsure}, "mount.options": {kind: unsure}, "lastmountpoint": {kind: unsure},
		"range": {kind: drop}, "created": {kind: drop}, "modified": {kind: drop}, "mounted": {kind: drop},
	}
)

// lshwForms are the forms of the members that say what a node is and that name a place on a bus or a device, any other text of
// which is redacted.
var lshwForms = map[string]*regexp.Regexp{
	"id": regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}(?::[0-9a-f]{1,3})?$`),
	"class": regexp.MustCompile(`^(?:system|bridge|memory|processor|address|storage|disk|tape|bus|network|display|input|` +
		`printer|multimedia|communication|power|volume|generic)$`),
	"units": regexp.MustCompile(`^(?:bytes|bits?|bit/s|Hz|m?[VW]|mAh|mWh)$`),
	"size":  lshwCount, "capacity": lshwCount, "clock": lshwCount, "width": lshwCount,
	"physid": regexp.MustCompile(`^[0-9a-f]{1,4}(?:[.:][0-9a-f]{1,4}){0,3}$`),
	"dev":    regexp.MustCompile(`^[0-9]{1,4}:[0-9]{1,7}$`),
	"handle": regexp.MustCompile(`^(?:DMI:[0-9A-F]{4}|(?:PCI|PCIBUS|USB|SCSI|PNP|ISA|PCMCIA)` +
		`:[0-9a-f]{1,8}(?::[0-9a-f]{1,2}){0,3}(?:\.[0-9a-f]{1,2})?|` +
		`GUID:[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})$`),
	"businfo": regexp.MustCompile(`^(?:pci|usb|cpu|scsi|ide|nvme|virtio|pnp|mmc|pcmcia|isa|sas|fan|power|input|i2c)[0-9]{0,3}` +
		`@[0-9a-f]{1,8}(?::[0-9a-f]{1,4}){0,2}(?:[.,][0-9a-f]{1,3}){0,6}$`),
}

var lshwCount = regexp.MustCompile(`^[0-9]{1,20}$`)

// lshwDevice are the names of devices and of the file systems every system mounts.
var lshwDevice = regexp.MustCompile(`^(?:/|/boot(?:/efi)?|/(?:var|home|usr|tmp|opt|srv)|(?:/dev/)?(?:sd[a-z]{1,3}[0-9]{0,3}|` +
	`sr[0-9]|cdrom|dvd|` +
	`ng[0-9]{1,3}n[0-9]{1,3}|nvme[0-9]{1,3}(?:(?:c[0-9]{1,3})?n[0-9]{1,3}(?:p[0-9]{1,3})?)?|sg[0-9]{1,3}|` +
	`dm-[0-9]{1,3}|md[0-9]{1,3}|vd[a-z][0-9]{0,3}|` +
	`fb[0-9]|hwmon[0-9]{1,3}|input[0-9/a-z]{1,9}|snd/[a-zA-Z0-9]{1,16}|dri/[a-zA-Z0-9]{1,12}|tty[A-Z]{0,3}[0-9]{0,3})|` +
	`input[0-9]{1,3}::(?:capslock|numlock|scrolllock|compose|kana|mail|charging|suspend|misc|mute|micmute)|` +
	`(?:scsi|usb|card|mmc|input)[0-9]{1,3}(?:/event[0-9]{1,3})?)$`)

// lshwPlaced are the nodes whose slot is where a site says that it is: of a board, a power supply and a battery.
var lshwPlaced = wordSet("core power battery")

// lshwCapability is a capability's name: a word of lshw's own or a processor's flag.
var lshwCapability = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:+-]{0,31}$`)

// frame is an object or an array that the reader is in. An object of a node's is named by its member.
type frame struct {
	object bool
	member string // of an object, the last member's name; of an array, that which holds it
	node   bool
	root   bool
	in     string // configuration, capabilities or hints
	id     string // of a node, once it is read
}

// readLSHW reads what lshw -json prints, a node or an array of them; a version of it prints several.
func readLSHW(data []byte) ([]part, error) {
	c := &cutter{data: data}
	d := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	var stack []frame
	for {
		k := d.PeekKind()
		if k == '"' || k == '0' {
			raw, err := d.ReadValue()
			if err != nil {
				return nil, ErrForm
			}
			end := int(d.InputOffset())
			c.keep(end - len(raw))
			n := len(c.parts)
			_, length := d.StackIndex(d.StackDepth())
			if len(stack) > 0 && stack[len(stack)-1].object && length%2 == 1 {
				c.member(end, &stack[len(stack)-1], unquote(raw))
			} else {
				c.leaf(end, stack, unquote(raw))
			}
			for i := range c.parts[n:] {
				c.parts[n+i].quoted = true
			}
			continue
		}
		tok, err := d.ReadToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, ErrForm
		}
		switch tok.Kind() {
		case '{', '[':
			stack = append(stack, below(stack, tok.Kind() == '{'))
		case '}', ']':
			stack = stack[:len(stack)-1]
		}
	}
	c.keep(len(data))
	return c.parts, nil
}

// below is the frame of an object or an array that begins in stack.
func below(stack []frame, object bool) frame {
	f := frame{object: object}
	if len(stack) == 0 {
		f.node, f.root = object, true
		return f
	}
	up := stack[len(stack)-1]
	f.member = up.member
	switch {
	case !up.object && !object:
	case !up.object:
		f.node, f.root = up.root || up.member == "children" && up.node, up.root
	case up.node && !object:
		f.node = true // an array of a node's, as its children or its names
	case up.node:
		f.in = up.member
	}
	return f
}

// member ends the part of a member's name.
func (c *cutter) member(end int, f *frame, name string) {
	f.member = name
	r, place := rule{}, "member"
	_, node := lshwNode[name]
	_, setting := lshwSettings[name]
	switch {
	case f.node && (node || name == "children" || name == "configuration" || name == "capabilities" || name == "hints"),
		f.in == "configuration" && setting, f.in == "hints" && name == "icon":
		r, place = rule{kind: fixed}, ""
	case f.in == "capabilities" && lshwCapability.MatchString(name):
		r, place = rule{kind: text}, "capability"
	}
	c.to(end, r, place)
}

// leaf ends the part of a string or a number.
func (c *cutter) leaf(end int, stack []frame, v string) {
	r, place := rule{}, "value"
	if len(stack) > 0 {
		f := stack[len(stack)-1]
		known := false
		switch {
		case f.node:
			r, known = lshwNode[f.member]
			if form := lshwForms[f.member]; form != nil && !form.MatchString(v) {
				r = rule{}
			}
			if f.member == "id" {
				stack[len(stack)-1].id = v
			}
			name, _, _ := strings.Cut(f.id, ":")
			switch {
			case f.member == "slot" && lshwPlaced[name]:
				r = rule{kind: unsure}
			case f.member == "vendor" && jedec.MatchString(v):
				r = rule{kind: fixed}
			case f.object && f.root && f.member == "id":
				r = rule{field, identity.Name}
			case f.member == "logicalname" && !lshwDevice.MatchString(v):
				// An interface has no path. A path that is not known is where a site mounts something.
				if r = (rule{field, identity.Name}); strings.HasPrefix(v, "/") {
					r = rule{kind: unsure}
				} else if sysNamed["net"].MatchString(v) || sysNamed["infiniband"].MatchString(v) {
					r = rule{kind: text}
				}
			}
		case f.in == "configuration":
			r, known = lshwSettings[f.member]
		case f.in == "capabilities" && lshwCapability.MatchString(f.member), f.in == "hints" && f.member == "icon":
			r, known = rule{kind: text}, true
			f.member = f.in
		}
		if known {
			place = f.member
		}
	}
	c.to(end, r, place)
}

// unquote is the text of a JSON string, or a number as it is.
func unquote(raw []byte) string {
	if raw[0] != '"' {
		return string(raw)
	}
	out, _ := jsontext.AppendUnquote(nil, raw) // the decoder has read it
	return string(out)
}
