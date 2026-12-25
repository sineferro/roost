// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"strings"

	"github.com/sineferro/roost/identity"
)

// lspciLabels are the labels of a function's lines, one tab in, and what is done with their values. A number is cut off a
// label before it is looked up.
var lspciLabels = map[string]rule{
	"DeviceName": {kind: text}, "Subsystem": {kind: public}, "Physical Slot": {kind: unsure}, "Control": {kind: text},
	"Status": {kind: text}, "Latency": {kind: text}, "Interrupt": {kind: text}, "Interrupts": {kind: text},
	"NUMA node": {kind: text}, "IOMMU group": {kind: text}, "Bus": {kind: text}, "Secondary status": {kind: text},
	"BridgeCtl": {kind: text}, "BIST result": {kind: text}, "Flags": {kind: text}, "Kernel driver in use": {kind: text},
	"Kernel modules": {kind: text}, "Region": {kind: text}, "I/O behind bridge": {kind: text},
	"Memory behind bridge": {kind: text}, "Prefetchable memory behind bridge": {kind: text}, "Memory window": {kind: text},
	"I/O window": {kind: text}, "Device tree node": {kind: drop},
}

// lspciBare are the beginnings of a function's lines that have no label.
var lspciBare = []string{"Memory at ", "I/O ports at ", "Expansion ROM at ", "[virtual] ", "!!! ", "BIST is running"}

// registers are the names that begin a line of a capability's registers, two tabs in, up to its first colon, or all of a
// line that has none. A line further in goes on from the one before.
var registers = wordSet(`ACSCap ACSCtl AERCap AFCap AFCtrl AFStatus ARICap ARICtl ATSCap ATSCtl Address Arb BAR Bridge CEMsk
	CESta CXLCap CXLCap2 CXLCap3 CXLCtl CXLCtl2 CXLPortCtl CXLSta CXLSta2 CapA CapB CapC Caps CntCtl CntSts Command Ctrl
	DOECap DOECtl DOESta Desc DevCap DevCap2 DevCap3 DevCtl DevCtl2 DevCtl3 DevSta DevSta2 DevSta3 DpcCap DpcCtl DpcSta
	ErrorSrc FBCap FBCtl FBCtl2 FBModTS FBSta FBSta2 Flags IDECap IDECtl IOVCap IOVCtl IOVSta L1SubCap L1SubCtl1 L1SubCtl2
	LaneErrStat LnkCap LnkCap2 LnkCtl LnkCtl2 LnkCtl3 LnkSta LnkSta2 Masking McastCap McastCtl MeasCtl PASIDCap PASIDCtl PBA
	PRICtl PRISta PTMCap PTMClockGranularity PTMControl PTMEffectiveGranularity Phy16Sta Phy32Cap Phy32Ctl Phy32Sta Phy64Sta
	PortCap PortCtl PortSta RootCap RootCmd RootCtl RootSta SltCap SltCtl SltSta Status UEMsk UESta UESvrt VC0 VC1 VC2 VC3
	VC4 VC5 VC6 VC7 Source RCiEPBitmap AssociatedBusNumbers Upstream Downstream Link`,
	"Vector table", "Initial VFs", "VF offset", "Supported Page Size", "VF Migration", "Page Request Capacity",
	"Port Arbitration Table", "Max snoop latency", "Max no snoop latency", "Interrupt vector mode supported",
	"Device specific mode supported", "Steering table in TPH capability structure", "Steering table in MSI-X table",
	"No steering table available", "Revision ID", "Region", "Secondary Status", "Bus Number", "Feature Capability",
	"Error Handling", "Link Control", "Link Config", "Link Frequency", "Link Error", "Link Frequency Capability",
	"PCIe DVSEC for CXL Devices", "PCIe DVSEC for Flex Bus Port", "GPF DVSEC for CXL Ports", "GPF DVSEC for CXL Devices",
	"GPF Phase 1 Timeout", "GPF Phase 2 Timeout", "GPF Phase 2 Duration", "GPF Phase 2 Power", "Register Locator DVSEC")

// registersDropped are those whose values are of no use: a packet's header, and addresses.
var registersDropped = wordSet("HeaderLog McastBAR McastReceiveVec McastBlockAllVec McastBlockUntransVec McastOverlayBAR",
	"Mapping Address Base")

// vpdFields are the fields of the Vital Product Data by both their letters, or by the first where the second only numbers
// them. The standard says what SN, YA and NA hold; what a vendor puts in its own is not known.
var vpdFields = map[string]rule{
	"PN": {kind: partNumber}, "EC": {kind: text}, "CC": {kind: text}, "FC": {kind: text}, "FN": {kind: text}, "CP": {kind: text},
	"RV": {kind: text}, "RW": {kind: text}, "RM": {kind: version},
	"SN": {field, identity.Serial}, "YA": {field, identity.Serial}, "NA": {field, identity.MAC},
	"MN": {kind: unsure}, "V": {kind: unsure}, "Y": {kind: unsure}, "Z": {kind: unsure},
}

// vpdLines are the lines of the Vital Product Data that are no field.
var vpdLines = wordSet("End", "Not readable", "No end tag found", "Read-only fields:", "Read/write fields:")

var (
	lspciSlot   = regexp.MustCompile(`^(?:[0-9a-f]{4,8}:)?[0-9a-f]{2}:[01][0-9a-f]\.[0-7] `)
	lspciNumber = regexp.MustCompile(` ?[0-9]{1,3}$`)
	lspciCap    = regexp.MustCompile(`^\tCapabilities: (?:<access denied>|\[[0-9a-f]{2,3}(?: v[0-9]+)?\][ \t]+)`)
	lspciSerial = regexp.MustCompile(`^Device Serial Number[ \t]+`)
	lspciVPD    = regexp.MustCompile(`^\t\t\t\[([0-9A-Z]{2})\] [A-Za-z -]+:`)
	// memory is a number that can only be a place in memory or in the ports, and longWord one too long for a register.
	memory   = regexp.MustCompile(`\b[0-9a-f]{4,16}(?:-[0-9a-f]{4,16})?\b`)
	longWord = regexp.MustCompile(`[0-9a-f]{9,}`)
)

const (
	vpdCap  = "Vital Product Data"
	vpdName = "\t\tProduct Name:"
)

// readLSPCI reads lspci at any verbosity, with or without -nn and -D: a line for each function, then its details by tabs.
func readLSPCI(data []byte) ([]part, error) {
	c := &cutter{data: data}
	var last rule // of the last line of registers
	vpd := false
	c.lines(func(line string) {
		begin, end := c.at, c.at+len(line)
		deep := strings.TrimLeft(line, "\t")
		switch tabs := len(line) - len(deep); {
		case tabs == 0:
			if slot := lspciSlot.FindString(line); slot != "" {
				c.keep(begin + len(slot))
				c.to(end, rule{kind: public}, "function")
			}
			vpd, last = false, rule{}
		case tabs == 1:
			head := lspciCap.FindString(line)
			rest := line[len(head):]
			vpd, last = head != "" && rest == vpdCap, rule{}
			if head == "" {
				c.functionLine(line)
				return
			}
			c.keep(begin + len(head))
			if name := lspciSerial.FindString(rest); name != "" {
				c.keep(begin + len(head) + len(name))
				c.value(rest[len(name):], rule{field, anyShape}, "device serial number")
				return
			}
			c.without(longWord, rest, rule{kind: text}, "capability")
		case vpd:
			c.vpdLine(line)
		default:
			if tabs == 2 {
				last = registerRule(deep)
			}
			if last.kind == text {
				c.without(longWord, line, last, "register")
			}
			c.value(string(c.data[c.at:end]), last, "register")
		}
	})
	return c.parts, nil
}

func registerRule(line string) rule {
	name, _, _ := strings.Cut(line, ":")
	switch {
	case registersDropped[name]:
		return rule{kind: drop}
	case strings.HasPrefix(name, "PriDiscTmr"), registers[name], registers[lspciNumber.ReplaceAllString(name, "")],
		strings.HasPrefix(name, "BAR="):
		return rule{kind: text}
	}
	return rule{}
}

// functionLine reads a line of a function that is no capability.
func (c *cutter) functionLine(line string) {
	begin := c.at
	for _, b := range lspciBare {
		if strings.HasPrefix(line[1:], b) {
			c.withoutMemory(line, rule{kind: text})
			return
		}
	}
	label, value, ok := strings.Cut(line[1:], ":")
	name := lspciNumber.ReplaceAllString(label, "")
	r, known := lspciLabels[name]
	if !ok || !known {
		c.value(line, rule{}, "detail")
		return
	}
	c.keep(begin + len(label) + 2)
	if name == "Region" || strings.HasSuffix(name, " window") || strings.HasSuffix(name, " behind bridge") {
		c.withoutMemory(value, r)
		return
	}
	if r.kind == unsure {
		c.slot(value, "physical slot")
		return
	}
	c.value(value, r, strings.ToLower(name))
}

// withoutMemory ends the part of a line that tells of memory, less each address. A size stays.
func (c *cutter) withoutMemory(line string, r rule) {
	begin := c.at
	for _, m := range memory.FindAllStringIndex(line, -1) {
		if m[0] > 0 && line[m[0]-1] == '=' {
			continue
		}
		c.to(begin+m[0], r, "memory")
		c.to(begin+m[1], rule{kind: drop}, "memory")
	}
	c.to(begin+len(line), r, "memory")
}

func (c *cutter) vpdLine(line string) {
	begin := c.at
	if vpdLines[strings.TrimSpace(line)] {
		c.keep(begin + len(line))
		return
	}
	if value, ok := strings.CutPrefix(line, vpdName); ok {
		c.keep(begin + len(vpdName))
		c.value(value, rule{kind: text}, "vpd product name")
		return
	}
	m := lspciVPD.FindStringSubmatch(line)
	if m == nil {
		c.value(line, rule{}, "vpd")
		return
	}
	r, known := vpdFields[m[1]]
	if !known {
		r, known = vpdFields[m[1][:1]]
	}
	if !known {
		c.value(line, rule{}, "vpd")
		return
	}
	c.keep(begin + len(m[0]))
	c.value(line[len(m[0]):], r, "vpd "+m[1])
}

// wordSet is a set of the words of a text and of whole phrases.
func wordSet(words string, phrases ...string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	for _, p := range phrases {
		set[p] = true
	}
	return set
}
