// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/identity"
)

// ipmiTables are the dumps whose lines are rows of a table, columns between bars, not fields.
var ipmiTables = []string{"sdr", "sel"}

// ipmiField is the name and the value of a line of a field layout, "name : value", read at its first colon whatever
// stands around it, each without the blanks around it; a colon inside a redaction, "<redacted:N>", is not one. A
// line with no colon, or none before it, is no field.
func ipmiField(line string) (name, value string, ok bool) {
	i := -1
	for at := 0; at < len(line); {
		j := strings.IndexByte(line[at:], ':')
		if j < 0 {
			return "", "", false
		}
		j += at
		if n := redactionAt(line, j); n > 0 {
			at = n
			continue
		}
		i = j
		break
	}
	if i < 0 {
		return "", "", false
	}
	if name = strings.TrimSpace(line[:i]); name == "" {
		return "", "", false
	}
	return name, strings.TrimSpace(line[i+1:]), true
}

// redactionAt is the end of the redaction whose colon stands at i of line, or 0.
func redactionAt(line string, i int) int {
	const prefix = "<redacted"
	if i < len(prefix) {
		return 0
	}
	if n := credential.MarkedAt(line[i-len(prefix):]); n > 0 {
		return i - len(prefix) + n
	}
	return 0
}

// ipmiSettings are the fields, by lower-case name, in which ipmitool prints a number or words of its own: of a FRU's chassis
// and date, of a LAN channel's settings, and of a controller's revisions.
var ipmiSettings = []string{
	"chassis type", "board mfg date",
	"set in progress", "auth type support", "auth type enable", "ip address source", "subnet mask", "ip header",
	"bmc arp control", "gratituous arp intrvl", "802.1q vlan id", "802.1q vlan priority", "rmcp+ cipher suites",
	"cipher suite priv max", "bad password threshold", "invalid password disable", "attempt count reset int.",
	"user lockout interval", "device id", "device revision", "firmware revision", "ipmi version", "manufacturer id",
	"manufacturer name", "product id", "device available", "provides device sdrs", "additional device support",
	"aux firmware rev info", "timestamp",
}

// ipmiTexts are the fields, by lower-case name, that hold what a maker wrote of a product, and so no identifier.
var ipmiTexts = []string{
	"fru device description", "chassis part number", "board mfg", "board product", "board part number",
	"product manufacturer", "product name", "product part number", "product version",
}

// ipmiClass is the class of the original a field holds by its name, and whether the name is known: a field of a class,
// or one known to hold none (class empty). A field whose name is not known may hold anything.
func ipmiClass(name string) (identity.Class, bool) {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "community"):
		return identity.Secret, true
	case strings.Contains(n, "serial"), strings.HasSuffix(n, "asset tag"), strings.HasSuffix(n, "service tag"),
		strings.HasSuffix(n, " extra"):
		return identity.Serial, true
	case strings.HasSuffix(n, "mac address"), strings.HasSuffix(n, "gateway mac"):
		return identity.MAC, true
	case n == "ip address", strings.HasSuffix(n, "gateway ip"):
		return identity.IP, true
	case strings.Contains(n, "guid"):
		return identity.UUID, true
	}
	return "", ipmiSetting(name) || slices.Contains(ipmiTexts, n)
}

// ipmiSetting says whether a field holds only what ipmitool itself makes.
func ipmiSetting(name string) bool { return slices.Contains(ipmiSettings, strings.ToLower(name)) }

// tellIPMI tells passed of the texts of the dump name that came through, from its lines as read and as written: a maker's or
// a site's, and those of an identifier's field that nothing replaced. A line that is no field goes on with the one above it.
func tellIPMI(passed *passing, name string, was, now []string) {
	field, setting := "line", false
	for i, l := range now {
		if slices.Contains(ipmiTables, name) {
			tellIPMIRow(passed, name, l)
			continue
		}
		n, v, ok := ipmiField(l)
		if !ok {
			if !setting || besideName(l) {
				passed.tell(name, field, strings.TrimSpace(l))
			}
			continue
		}
		field, setting = n, ipmiSetting(n)
		class, _ := ipmiClass(n)
		if _, before, _ := ipmiField(was[i]); !setting && (class == "" || v == before) || besideName(v) {
			passed.tell(name, n, v)
		}
	}
}

// tellIPMIRow is tellIPMI for a row of a table: a sensor's name, which its reading follows, and what an event says, which its
// number, its date and its time stand before.
func tellIPMIRow(passed *passing, name, row string) {
	cells := strings.Split(row, "|")
	for i, c := range cells {
		field := "sensor"
		switch {
		case len(cells) == 1:
			field = "line"
		case name == "sdr" && i > 0, name == "sel" && (i < 3 || c == " Asserted" || c == " Deasserted"):
			if !besideName(c) {
				continue
			}
			field = "cell"
		case i > 3:
			field = "event"
		}
		passed.tell(name, field, strings.TrimSpace(c))
	}
}
