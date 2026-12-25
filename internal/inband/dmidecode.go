// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"strings"

	"github.com/sineferro/roost/identity"
)

// dmiTitles are the names of the structures. What a vendor's own structure holds is not known, so it has no name here.
var dmiTitles = wordSet("", "BIOS Information", "Platform Firmware Information", "System Information",
	"Base Board Information", "Chassis Information", "Processor Information", "Memory Controller Information",
	"Memory Module Information", "Cache Information", "Port Connector Information", "System Slot Information",
	"On Board Device Information", "OEM Strings", "System Configuration Options", "BIOS Language Information",
	"Firmware Language Information", "Group Associations", "System Event Log", "Physical Memory Array", "Memory Device",
	"32-bit Memory Error Information", "64-bit Memory Error Information", "Memory Array Mapped Address",
	"Memory Device Mapped Address", "Built-in Pointing Device", "Portable Battery", "System Reset", "Hardware Security",
	"System Power Controls", "Voltage Probe", "Cooling Device", "Temperature Probe", "Electrical Current Probe",
	"Out-of-band Remote Access", "Boot Integrity Services Entry Point", "System Boot Information", "Management Device",
	"Management Device Component", "Management Device Threshold Data", "Memory Channel", "IPMI Device Information",
	"System Power Supply", "Additional Information", "Onboard Device", "Management Controller Host Interface",
	"TPM Device", "Processor Additional Information", "Firmware Inventory Information", "String Property", "OEM-specific Type",
	"Unknown Type", "Inactive", "End Of Table")

// dmiFields are the labels whose values are not simply kept.
var dmiFields = map[string]rule{
	"Serial Number": {field, identity.Serial}, "Asset Tag": {field, identity.Serial},
	"SBDS Serial Number": {field, identity.Serial}, "Service Tag": {field, identity.Serial},
	"SerialNumber": {field, identity.Serial}, "UUID": {field, identity.UUID}, "Service UUID": {field, identity.UUID},
	"MAC Address": {field, identity.MAC}, "Redfish Service Hostname": {field, identity.Name},
	"IPv4 Address": {field, identity.IP}, "IPv6 Address": {field, identity.IP},
	"IPv4 Redfish Service Address": {field, identity.IP}, "IPv6 Redfish Service Address": {field, identity.IP},
	"IPv4 Mask": {kind: drop}, "IPv6 Mask": {kind: drop}, "IPv4 Redfish Service Mask": {kind: drop},
	"IPv6 Redfish Service Mask": {kind: drop}, "Redfish Service Vlan": {kind: drop},
	// Whatever a vendor or a site wrote: a service tag or a MAC address as often as a word.
	"String": {kind: unsure}, "Option": {kind: unsure}, "Header and Data": {kind: drop}, "Strings": {kind: drop},
	"OEM-specific Information": {kind: drop}, "OEM Information": {kind: drop}, "Vendor Syndrome": {kind: drop},
	"SBDS Manufacture Date": {kind: drop}, "Manufacture Date": {kind: drop}, "Base Address": {kind: drop},
	// Where a site says that it put the machine.
	"Location In Chassis": {kind: unsure},
	"Address":             {kind: drop}, "Entry Point Address": {kind: drop}, "Starting Address": {kind: drop},
	"Ending Address": {kind: drop}, "Memory Array Address": {kind: drop}, "Device Address": {kind: drop},
	"Access Address": {kind: drop}, "Change Token": {kind: drop},
	"Version": {kind: version}, "BIOS Revision": {kind: version}, "Platform Firmware Revision": {kind: version},
	"Firmware Revision": {kind: version}, "Firmware Version": {kind: version}, "Specification Version": {kind: version},
	"Lowest Supported Firmware Version": {kind: version},
}

// dmiKept are the labels whose values, and the items below them, are kept. A number that only counts is cut off a label
// before it is looked up.
var dmiKept = wordSet(`Accuracy Associativity Attributes Buttons Cache Capabilities Characteristics Chemistry Core Depopulated
	Description Family Features Flags Function Granularity Handle Height ID Items Level Load Location Locator Lock
	Manufacturer Name Operation Pitch Rank RCD PMIC0 Resolution Revision Set Signature Size Socket Speed State Status Technology
	Timeout Tolerance Type Upgrade Updatable Use Value Vendor Voltage Write-Protect idProduct idVendor SubVendorID SubDeviceID`,
	"Release Date", "Runtime Size", "ROM Size", "Product Name", "Wake-up Type", "SKU Number", "Features",
	"Chassis Handle", "Contained Object Handles", "Boot-up State", "Power Supply State",
	"Thermal State", "Security Status", "Number Of Power Cords", "Contained Elements", "Rack Type", "Rack Height",
	"Socket Designation", "External Clock", "Max Speed", "Current Speed", "L1 Cache Handle", "L2 Cache Handle",
	"L3 Cache Handle", "Part Number", "Core Count", "Core Enabled", "Thread Count", "Thread Enabled",
	"Error Detecting Method", "Error Correcting Capabilities", "Supported Interleave", "Current Interleave",
	"Maximum Memory Module Size", "Maximum Total Memory Size", "Supported Speeds", "Supported Memory Types",
	"Memory Module Voltage", "Associated Memory Slots", "Enabled Error Correcting Capabilities", "Bank Connections",
	"Installed Size", "Enabled Size", "Error Status", "Configuration", "Operational Mode", "Maximum Size",
	"Supported SRAM Types", "Installed SRAM Type", "Error Correction Type", "System Type", "Internal Reference Designator",
	"Internal Connector Type", "External Reference Designator", "External Connector Type", "Port Type", "Designation",
	"Data Bus Width", "Data Bus Width (Base)", "Current Usage", "Length", "Bus Address", "Peer Devices", "Peer Device",
	"PCI Express Generation", "Slot Physical Width", "Language Description Format", "Installable Languages",
	"Currently Installed Language", "Area Length", "Header Start Offset", "Header Length", "Data Start Offset",
	"Access Method", "Header Format", "Supported Log Type Descriptors", "Descriptor", "Data Format", "Maximum Capacity",
	"Error Information Handle", "Number Of Devices", "Array Handle", "Total Width", "Data Width", "Form Factor",
	"Bank Locator", "Type Detail", "Configured Memory Speed", "Configured Clock Speed", "Minimum Voltage", "Maximum Voltage",
	"Configured Voltage", "Memory Technology", "Memory Operating Mode Capability", "Module Manufacturer ID",
	"Module Product ID", "Memory Subsystem Controller Manufacturer ID", "Memory Subsystem Controller Product ID",
	"Non-Volatile Size", "Volatile Size", "Cache Size", "Logical Size", "PMIC0 Manufacturer ID", "PMIC0 Revision Number",
	"RCD Manufacturer ID", "RCD Revision Number", "Range Size", "Physical Array Handle", "Partition Width",
	"Physical Device Handle", "Memory Array Mapped Address Handle", "Partition Row Position", "Interleave Position",
	"Interleaved Data Depth", "Interface", "Design Capacity", "Design Voltage", "SBDS Version", "Maximum Error",
	"SBDS Chemistry", "Watchdog Timer", "Boot Option", "Boot Option On Limit", "Reset Count", "Reset Limit",
	"Timer Interval", "Power-On Password Status", "Keyboard Password Status", "Administrator Password Status",
	"Front Panel Reset Status", "Next Scheduled Power-on", "Maximum Value", "Minimum Value", "Nominal Value",
	"Temperature Probe Handle", "Cooling Unit Group", "Nominal Speed", "Address Type", "Management Device Handle",
	"Component Handle", "Threshold Handle", "Lower Non-critical Threshold", "Upper Non-critical Threshold",
	"Lower Critical Threshold", "Upper Critical Threshold", "Lower Non-recoverable Threshold",
	"Upper Non-recoverable Threshold", "Maximal Load", "Device Load", "Device Handle", "Interface Type",
	"I2C Slave Address", "NV Storage Device Address", "NV Storage Device", "Register Spacing",
	"Interrupt Polarity", "Interrupt Trigger Mode", "Interrupt Number", "Power Unit Group", "Model Part Number",
	"Max Power Capacity", "Input Voltage Range Switching", "Plugged", "Hot Replaceable", "Input Voltage Probe Handle",
	"Cooling Device Handle", "Input Current Probe Handle", "Referenced Handle", "Referenced Offset",
	"Reference Designation", "Type Instance", "Host Interface Type", "Device Type", "Protocol ID",
	"Host IP Assignment Type", "Host IP Address Format", "Redfish Service IP Discovery Type",
	"Redfish Service IP Address Format", "Redfish Service Port", "Vendor ID", "Firmware Component Name", "Firmware ID",
	"Image Size", "Associated Components", "Device Characteristics")

var (
	dmiPreamble = regexp.MustCompile(`^(?:# dmidecode [0-9]{1,3}\.[0-9]{1,3}|Getting SMBIOS data from sysfs\.|` +
		`(?:SMBIOS|Legacy DMI) [0-9]{1,3}(?:\.[0-9]{1,3}){1,2} present\.|` +
		`# SMBIOS implementations newer than version [0-9]{1,3}(?:\.[0-9]{1,3}){1,2} are not|` +
		`# fully supported by this version of dmidecode\.|[0-9]{1,6} structures occupying [0-9]{1,9} bytes\.)$`)
	dmiHandle = regexp.MustCompile(`^Handle 0x[0-9A-F]{4}, DMI type [0-9]{1,3}, [0-9]{1,3} bytes\.?$`)
	dmiTable  = regexp.MustCompile(`^Table at 0x[0-9A-Fa-f]+\.$`)
	// dmiCPU is the identification of a processor's model, eight pairs of digits that are no address.
	dmiCPU = regexp.MustCompile(`^(?:[0-9A-F]{2} ){7}[0-9A-F]{2}$`)
	// dmiPort is a place among the ports or on the SMBus, and no address in memory.
	dmiPort = regexp.MustCompile(`^(?:0x0{12}[0-9A-F]{4} \(I/O\)|0x[0-9A-F]{2} \(SMBus\))$`)
	// jedec is the number that JEDEC gave a maker of memory, as a module holds it: after bytes that count its page, or twice.
	jedec = regexp.MustCompile(`^(?:(?:7F){0,6}[0-9A-F]{2,4}0{6,}|[0-9A-F]{4}0{4}[0-9A-F]{4})$`)
	// dmiCount is a number that a label ends in, or holds between words.
	dmiCount = regexp.MustCompile(` [0-9]{1,5}(?: |$)`)
)

// dmiPlaced are the structures whose Location is one of a list, and not of a site's words.
var dmiPlaced = wordSet("", "Cache Information", "Physical Memory Array", "Voltage Probe", "Cooling Device", "Temperature Probe",
	"Electrical Current Probe")

// dmiTitle is the name of a structure without the number that some have.
func dmiTitle(line string) string {
	return strings.TrimSpace(dmiCount.ReplaceAllString(line, " "))
}

// dmiNumber says whether a value is a number that is long and yet none of one machine's, in the form that its label has.
func dmiNumber(title, label, v string) bool {
	switch label {
	case "ID":
		return dmiCPU.MatchString(v)
	case "Base Address":
		return dmiPort.MatchString(v)
	case "Manufacturer":
		return title == "Memory Device" && len(v) <= 16 && jedec.MatchString(v)
	}
	return false
}

// dmiValue is what is done with the value of a label in a structure. One of a vendor's own may mean by a label what it likes,
// so only those that identify are taken at their word there.
func dmiValue(title, label string) (rule, bool) {
	r, known := dmiRule(label)
	switch {
	case title == "" && known: // cut off
	case label == "Location" && !dmiPlaced[title]:
		return rule{kind: unsure}, known
	case known && !dmiTitles[title] && (r.kind == text || r.kind == version):
		return rule{}, known
	}
	return r, known
}

// dmiRule is what is done with the value of a label.
func dmiRule(label string) (rule, bool) {
	for _, l := range []string{label, strings.TrimSpace(dmiCount.ReplaceAllString(label, " "))} {
		if r, ok := dmiFields[l]; ok {
			return r, true
		}
		if dmiKept[l] {
			return rule{kind: text}, true
		}
	}
	return rule{}, false
}

// readDMI reads the text of dmidecode: for each structure its handle and its name, then its labels one tab in, and below a
// label its items or labels of their own.
func readDMI(data []byte) ([]part, error) {
	c := &cutter{data: data}
	var items rule // what is done with the items below the last label
	below := ""    // what those items are
	title := ""    // of the structure, or none before the first
	c.lines(func(line string) {
		begin, end := c.at, c.at+len(line)
		deep := strings.TrimLeft(line, "\t")
		tabs := len(line) - len(deep)
		switch {
		case tabs == 0:
			items, title = rule{}, dmiTitle(line)
			switch {
			case dmiHandle.MatchString(line), dmiPreamble.MatchString(line):
				c.to(end, rule{kind: fixed}, "structure")
				title = ""
			case dmiTitles[title]:
				c.keep(end)
			case dmiTable.MatchString(line):
				c.to(end, rule{kind: drop}, "table address")
			default:
				c.to(end, rule{}, "structure")
			}
			return
		case tabs > 1 && items.kind == drop:
			c.value(line, items, "items")
			return
		}
		label, value, ok := strings.Cut(deep, ":")
		ok = ok && !strings.HasSuffix(label, "<redacted") // the colon is a redaction's, in an item
		r, known := dmiValue(title, label)
		switch {
		case ok && known:
			if tabs == 1 {
				items, below = r, strings.ToLower(label)+" items"
			}
			c.keep(begin + tabs + len(label) + 1)
			if dmiNumber(title, label, strings.TrimSpace(value)) {
				r = rule{kind: fixed}
			}
			c.value(value, r, strings.ToLower(label))
		case tabs > 1 && !ok:
			c.keep(begin + tabs)
			place := "items"
			if items.kind != unread {
				place = below
			}
			c.to(end, items, place)
		default:
			if tabs == 1 {
				items = rule{}
			}
			c.value(line, rule{}, "label")
		}
	})
	return c.parts, nil
}
