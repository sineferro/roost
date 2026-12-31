// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

const (
	maxMemory       = 8 << 30
	maxFlash        = 4 << 30
	maxEMMC         = 64 << 30 // no smaller than any image, as an image may be an eMMC's
	maxEnvironment  = 1 << 20
	maxIndex        = 15
	maxReady        = 30 * time.Minute
	maxUSBPorts     = 7 // the ports of the firmware's virtual hub
	maxHub          = 128
	defaultReady    = 3 * time.Minute
	defaultLinkPort = 80
	bmcController   = "bmc"
	macText         = "aa:bb:cc:dd:ee:ff"
	whyOpens        = "opens a file, socket or program of the host"
	// maxLineDelay bounds a line's delay: a board's gap between its power lines falls well inside a firmware's power-good
	// watchdog, which is about a second.
	maxLineDelay = time.Second
)

var (
	// What opens a file, socket or program of the host, or names a backend of the emulator's that may, by the name the
	// emulator would be handed: an option key or a global's property, a device driver, a driver's prefix, or a device that
	// takes a character device. No file may say these, whatever plays it: the list is what is harmful, not what is supported.
	opensKeys = nameSet(`chardev netdev drive file filename path script downscript fd fds vhostfd vhostfds sock socket host
		hostfwd guestfwd smb tftp bootfile dumpdtb dtb kernel initrd append firmware bios memory-backend memdev mem-path share
		logfile romfile pflash0 pflash1 sdrfile frudatafile cdat pcap pcapfile jsonfile vpd-file evdev hidraw shim rootdir
		sysfsdev serial0 audiodev accel spdm-port ebpf-rss-fds lsa pmrdev persistent-memdev volatile-memdev volatile-dc-memdev`)
	opensDrivers = nameSet(`loader guest-loader isa-serial pci-serial pci-serial-2x pci-serial-4x usb-serial usb-braille
		virtserialport virtconsole ipmi-bmc-extern i2c-extern i2c-extern-controller usb-redir-export usb-mtp u2f-passthru
		espi-extern ipoctal232 tpci200 rocker`)
	opensPrefixes = strings.Fields(`vfio vhost ivshmem virtio-9p usb-host usb-redir xen tpm- ccid- virtio-input-host uefi-vars`)
	// Keys of these shapes name a character device or a file, whatever device has them.
	opensShape = regexp.MustCompile(`^(chardev[0-9]*|pcap.*|.*file)$`)

	lineKeys = strings.Fields(`power-out reset-out nmi-out standby-good power-good host-ready post-complete power-button
		reset-button nmi-button id-button sio-power-good sio-s5 sio-on-control`)
	undelayed = nameSet(`power-out reset-out nmi-out power-button reset-button nmi-button id-button`)

	passName    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	passValue   = regexp.MustCompile(`^[A-Za-z0-9._:+-]{1,64}$`)
	imageDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
	console     = regexp.MustCompile(`^ttyS([0-9]|1[0-5])$`)
	// A path of the emulator's object tree, which no part of steps up; it names a device of the board and opens nothing.
	hubPath = regexp.MustCompile(`^/machine(/[A-Za-z0-9_:+-][A-Za-z0-9._:+-]*)+$`)
	uuid    = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

func nameSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// opensHost says whether a name, with its underscores read as the emulator reads them, is a key that opensKeys holds or
// opensShape matches (any dotted part of it), or a driver that opensDrivers holds or that starts with one of opensPrefixes.
func opensHost(name string, drivers bool) bool {
	name = strings.ReplaceAll(name, "_", "-")
	if !drivers {
		return slices.ContainsFunc(strings.Split(name, "."), func(w string) bool {
			return opensKeys[w] || opensShape.MatchString(w)
		})
	}
	return opensDrivers[name] || slices.ContainsFunc(opensPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

func printable(s string) bool {
	return !slices.ContainsFunc([]byte(s), func(b byte) bool { return b < 0x20 || b > 0x7e })
}

// emuCheck holds one file to its rules, in the controller of the topology it is for.
type emuCheck struct {
	file        string
	controller  string
	controllers map[string]Controller
	levels      []string
	hw          *Hardware
}

func (c emuCheck) bad(at, why string) error {
	return &fileError{file: c.file, why: &fault.Error{Kind: ErrMalformed, At: at, Why: why}}
}

func (c emuCheck) ref(at, why string) error {
	return &fileError{file: c.file, why: &fault.Error{Kind: ErrReference, At: at, Why: why}}
}

// checkEmulation holds a controller's emulation file to its rules.
func checkEmulation(file, controller string, e *Emulation, t *Topology, h *Hardware) error {
	c := emuCheck{file: file, controller: controller, controllers: t.Controllers, levels: t.Controllers[controller].Levels, hw: h}
	if len(e.Recipes) == 0 {
		return c.bad("/recipes", "no recipe")
	}
	held := map[string]bool{}
	for i := range e.Recipes {
		r, at := &e.Recipes[i], "/recipes/"+strconv.Itoa(i)
		if err := c.holds(at, r, len(e.Recipes) == 1, held); err != nil {
			return err
		}
		for _, check := range []func(string, *Recipe) error{c.images, c.machine, c.wiring, c.storage, c.network, c.environment,
			c.links, c.hostSide, c.lines, c.usb, c.espi, c.adc, c.scalars, c.clock} {
			if err := check(at, r); err != nil {
				return err
			}
		}
	}
	return nil
}

// holds checks the levels a recipe holds for against the controller's and against those of the recipes before it.
func (c emuCheck) holds(at string, r *Recipe, only bool, held map[string]bool) error {
	if len(r.Levels) == 0 && !only {
		return c.bad(at, "a recipe for every level beside others")
	}
	for j, l := range r.Levels {
		lat := fmt.Sprintf("%s/levels/%d", at, j)
		switch {
		case !slices.Contains(c.levels, l):
			return c.ref(lat, "a level the controller does not list")
		case held[l]:
			return c.bad(lat, "a level held by another recipe")
		}
		held[l] = true
	}
	return nil
}

func (c emuCheck) images(at string, r *Recipe) error {
	seen := map[string]bool{}
	for j, im := range r.Images {
		iat := fmt.Sprintf("%s/images/%d/sha256", at, j)
		switch {
		case !imageDigest.MatchString(im.SHA256):
			return c.bad(iat, "an image digest that is not 64 lowercase hexadecimal characters")
		case seen[im.SHA256]:
			return c.bad(iat, "an image digest twice")
		}
		seen[im.SHA256] = true
	}
	return nil
}

// options holds the pass-through options and globals at at: names, values and what they may open.
func (c emuCheck) options(at string, m map[string]Value, globals bool) error {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		switch {
		case !passName.MatchString(k) || globals && !strings.Contains(k, "."):
			return c.bad(at, "a name outside the allowed form")
		case opensHost(k, false):
			return c.bad(at, whyOpens)
		case !passValue.MatchString(string(m[k])):
			return c.bad(at, whyOpens)
		}
	}
	return nil
}

func (c emuCheck) driver(at, d string) error {
	switch {
	case !passName.MatchString(d):
		return c.bad(at, "a driver name outside the allowed form")
	case opensHost(d, true):
		return c.bad(at, whyOpens)
	}
	return nil
}

func (c emuCheck) bus(at, b string) error {
	if !passName.MatchString(b) {
		return c.bad(at, "a bus name outside the allowed form")
	}
	return nil
}

func (c emuCheck) machine(at string, r *Recipe) error {
	m := r.Machine
	switch {
	case !passName.MatchString(m.Type):
		return c.bad(at+"/machine/type", "a machine type outside the allowed form")
	case m.Memory != 0 && (m.Memory < 0 || m.Memory%(1<<20) != 0 || m.Memory > maxMemory):
		return c.bad(at+"/machine/memory", "a memory that is no whole number of MiB within the bound")
	}
	if err := c.options(at+"/machine/options", m.Options, false); err != nil {
		return err
	}
	return c.options(at+"/globals", r.Globals, true)
}

// wiring checks the devices and the i2c reads, which share the addresses of the buses. A part behind a multiplexer shares
// them with the others of its channel and with what is on the bus itself, which is on the wire whichever channel is selected;
// the multiplexer's own address is the bus's and every channel's.
func (c emuCheck) wiring(at string, r *Recipe) error {
	type slot struct {
		bus          string
		mux, channel int
		addr         int
	}
	taken := map[slot]bool{}
	// muxes and behind are the addresses of each bus that a multiplexer has, and a part on a channel of one.
	muxes, behind := map[slot]bool{}, map[slot]bool{}
	for _, x := range r.I2C {
		if x.Mux != nil {
			muxes[slot{bus: x.Bus, addr: x.Mux.Address}] = true
			behind[slot{bus: x.Bus, addr: x.Address}] = true
			if x.Kind == PartCPLDConfig {
				behind[slot{bus: x.Bus, addr: x.Address + 3}] = true
			}
		}
	}
	// written is the addresses that a firmware device writes to, which no part of its bus can be at.
	written := map[slot]bool{}
	address := func(at string, s slot, optional bool) error {
		switch {
		case s.addr == 0 && optional:
			return nil
		case s.addr < 0x08 || s.addr > 0x77:
			return c.bad(at, "an address outside 0x08 to 0x77")
		case taken[s] || muxes[slot{bus: s.bus, addr: s.addr}] || s.mux == 0 && behind[s] ||
			written[slot{bus: s.bus, addr: s.addr}]:
			return c.bad(at, "an address of its bus in use")
		}
		taken[s] = true
		return nil
	}
	for j, d := range r.Devices {
		dat := fmt.Sprintf("%s/devices/%d", at, j)
		if err := cmp.Or(c.driver(dat+"/driver", d.Driver), c.bus(dat+"/bus", d.Bus),
			address(dat+"/address", slot{bus: d.Bus, addr: d.Address}, true),
			c.options(dat+"/options", d.Options, false)); err != nil {
			return err
		}
	}
	configured := map[string]bool{}
	for j, x := range r.I2C {
		xat := fmt.Sprintf("%s/i2c/%d", at, j)
		if err := c.bus(xat+"/bus", x.Bus); err != nil {
			return err
		}
		s := slot{bus: x.Bus, addr: x.Address}
		if m := x.Mux; m != nil {
			switch {
			case m.Address < 0x70 || m.Address > 0x77:
				return c.bad(xat+"/mux/address", "a multiplexer's address outside 0x70 to 0x77")
			case m.Channel == nil || *m.Channel < 0 || *m.Channel > 7:
				return c.bad(xat+"/mux/channel", "a channel outside 0 to 7")
			}
			s.mux, s.channel = m.Address, *m.Channel
		}
		if err := cmp.Or(address(xat+"/address", s, false), c.part(xat, x)); err != nil {
			return err
		}
		switch x.Kind {
		case PartPLDM:
			to := slot{bus: x.Bus, addr: x.Controller}
			if x.Controller < 0x08 || x.Controller > 0x77 || taken[to] || muxes[to] || behind[to] {
				return c.bad(xat+"/controller", "an address outside 0x08 to 0x77, or that of a part of the bus")
			}
			written[to] = true
		case PartCPLDConfig:
			s.addr += 3
			if err := address(xat+"/address", s, false); err != nil {
				return err
			}
			if configured[x.Of] {
				return c.bad(xat+"/of", "a part with a configuration port already")
			}
			configured[x.Of] = true
		}
	}
	for j, x := range r.I2C {
		if x.Kind == PartCPLD && x.Of != "" && !configured[x.Of] {
			return c.ref(fmt.Sprintf("%s/i2c/%d/of", at, j), "a part with no configuration port in the recipe")
		}
	}
	if r.SSIF != nil {
		bus, addr := r.SSIF.Bus, r.SSIF.Address
		if err := cmp.Or(c.bus(at+"/ssif/bus", bus), address(at+"/ssif/address", slot{bus: bus, addr: addr}, false)); err != nil {
			return err
		}
	}
	return nil
}

func (c emuCheck) network(at string, r *Recipe) error {
	serving := 0
	seen := map[string]bool{}
	for j, p := range r.Network {
		pat := fmt.Sprintf("%s/network/%d/port", at, j)
		switch {
		case !naming.Valid(p.Port):
			return c.bad(pat, "a port name outside the allowed form")
		case seen[p.Port]:
			return c.bad(pat, "a port twice")
		}
		seen[p.Port] = true
		if p.Serves {
			serving++
		}
	}
	if serving != 1 {
		return c.bad(at+"/network", "not exactly one serving port")
	}
	return nil
}

func (c emuCheck) environment(at string, r *Recipe) error {
	e := r.Environment
	if e == nil {
		return nil
	}
	eat := at + "/environment"
	switch {
	case e.Size < 8 || e.Size > maxEnvironment:
		return c.bad(eat+"/size", "a size outside 8 bytes to 1 MiB")
	case e.At < 0 || e.At > r.Storage[0].Size-e.Size:
		return c.bad(eat, "an environment outside the boot flash")
	case len(e.Set) == 0:
		return c.bad(eat+"/set", "no variable")
	}
	if d := e.Defaults; d != nil {
		switch {
		case d.Size < 1 || d.Size > maxEnvironment:
			return c.bad(eat+"/defaults/size", "a size outside 1 byte to 1 MiB")
		case d.At < 0 || d.At > maxEMMC-d.Size:
			return c.bad(eat+"/defaults/at", "an offset outside any image")
		}
	}
	ports := map[string]bool{}
	for _, p := range r.Network {
		ports[p.Port] = true
	}
	used := Size(1)
	for _, v := range e.Set {
		vat, text := eat+"/set", v.Value.Text
		if n := len(v.Name); n < 1 || n > 64 || !printable(v.Name) || strings.ContainsAny(v.Name, "= ") {
			return c.bad(vat, "a variable name that is not 1 to 64 printable characters without = or space")
		}
		vat += "/" + jsondoc.Escape(v.Name)
		switch {
		case v.Value.MAC != "" && !ports[v.Value.MAC]:
			return c.ref(vat, "the address of a port the network does not list")
		case v.Value.MAC != "":
			text = macText
		case !printable(text):
			return c.bad(vat, "a value that is not printable ASCII")
		}
		used += Size(len(v.Name) + len(text) + 2)
	}
	if used > e.Size-4 {
		return c.bad(eat+"/set", "variables that do not fit the environment")
	}
	return nil
}

func (c emuCheck) links(at string, r *Recipe) error {
	for j, l := range r.Links {
		lat := fmt.Sprintf("%s/links/%d", at, j)
		if _, ok := c.controllers[l.To]; !ok {
			return c.ref(lat+"/to", "a controller the topology does not list")
		}
		net, err := netip.ParsePrefix(l.Net)
		peer, perr := netip.ParseAddr(l.Peer)
		if err := cmp.Or(c.driver(lat+"/as", l.As), c.bus(lat+"/bus", l.Bus),
			c.options(lat+"/options", l.Options, false)); err != nil {
			return err
		}
		switch {
		case err != nil || !net.Addr().Is4() || net.Bits() < 8 || net.Bits() > 30:
			return c.bad(lat+"/net", "a network that is no IPv4 prefix of 8 to 30 bits")
		case perr != nil || !net.Contains(peer):
			return c.bad(lat+"/peer", "a peer outside the network")
		case l.Port < 1 || l.Port > 65535:
			return c.bad(lat+"/port", "a port outside 1 to 65535")
		}
	}
	return nil
}

// hostSide refuses, for a controller other than the BMC, what only the BMC has toward the host.
func (c emuCheck) hostSide(at string, r *Recipe) error {
	if c.controller == bmcController {
		return nil
	}
	for _, k := range []struct {
		name string
		has  bool
	}{{"lines", len(r.Lines) > 0}, {"kcs", r.KCS != 0}, {"console", r.Console != ""},
		{"ssif", r.SSIF != nil}, {"post-codes", r.PostCodes}, {"espi", r.ESPI != nil}, {"usb", r.USB != nil}} {
		if k.has {
			return c.bad(at+"/"+k.name, "a key that only the BMC's file has: it alone is wired to the host")
		}
	}
	return nil
}

func (c emuCheck) lines(at string, r *Recipe) error {
	pins := map[string]bool{}
	for _, k := range slices.Sorted(maps.Keys(r.Lines)) {
		l, lat := r.Lines[k], at+"/lines/"+k
		switch {
		case !slices.Contains(lineKeys, k):
			return c.bad(at+"/lines", "a line outside the closed list")
		case !passValue.MatchString(l.Pin):
			return c.bad(lat+"/pin", "a pin's name outside the allowed form")
		case l.Active != "low" && l.Active != "high":
			return c.bad(lat+"/active", "an active level that is neither low nor high")
		case len(l.Name) > 64 || !printable(l.Name):
			return c.bad(lat+"/name", "a note that is not up to 64 printable characters")
		case pins[l.Pin]:
			return c.bad(lat+"/pin", "a pin of another line")
		case l.Mode != "" && (k != "power-out" || l.Mode != LineLevel):
			return c.bad(lat+"/mode", "a mode that is not level on the power line")
		case (l.Delay != LineDelay{}) && undelayed[k]:
			return c.bad(lat+"/delay", "a delay on an output or a button")
		case l.Delay.Assert < 0 || l.Delay.Assert > maxLineDelay || l.Delay.Deassert < 0 || l.Delay.Deassert > maxLineDelay:
			return c.bad(lat+"/delay", "a delay that is not from 0 to 1 second")
		}
		pins[l.Pin] = true
	}
	return nil
}

func (c emuCheck) usb(at string, r *Recipe) error {
	switch u := r.USB; {
	case u == nil:
		return nil
	case len(u.Hub) > maxHub || !hubPath.MatchString(u.Hub):
		return c.bad(at+"/usb/hub", "a hub that is no path below /machine of up to 128 bytes")
	case u.Ports < 1 || u.Ports > maxUSBPorts:
		return c.bad(at+"/usb/ports", "a number of ports outside 1 to 7")
	}
	return c.driver(at+"/usb/driver", r.USB.Driver)
}

func (c emuCheck) espi(at string, r *Recipe) error {
	if r.ESPI == nil || r.ESPI.Temperature == "" {
		return nil
	}
	if _, ok := c.hw.Signals[r.ESPI.Temperature]; !ok {
		return c.ref(at+"/espi/temperature", "a signal the hardware does not have")
	}
	return nil
}

func (c emuCheck) clock(at string, r *Recipe) error {
	k := r.Clock
	switch {
	case k == nil:
		return nil
	case slices.ContainsFunc(r.I2C, func(x RecipeI2C) bool { return x.Kind == PartClock }):
		return c.bad(at+"/clock", "a clock of the registers beside a clock chip, which would give the firmware two")
	case !passName.MatchString(k.RTC):
		return c.bad(at+"/clock/rtc", "a layout's name outside the allowed form")
	case k.At == 0 || k.At%4 != 0:
		return c.bad(at+"/clock/at", "an address that is no whole word")
	}
	return nil
}

func (c emuCheck) scalars(at string, r *Recipe) error {
	switch {
	case r.KCS != 0 && (r.KCS < 1 || r.KCS > 4):
		return c.bad(at+"/kcs", "a channel outside 1 to 4")
	case r.KCS != 0 && r.SSIF != nil:
		return c.bad(at+"/ssif", "an interface beside the KCS channel, which the host has one of")
	case r.Console != "" && !console.MatchString(r.Console):
		return c.bad(at+"/console", "a console that is no serial port of ttyS0 to ttyS15")
	case r.Ready.Within <= 0 || r.Ready.Within > maxReady:
		return c.bad(at+"/ready/within", "a bound that is not above 0 and within 30 minutes")
	}
	return nil
}
