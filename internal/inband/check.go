// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"bytes"
	"encoding/json/jsontext"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/scan"
)

// Finding is what Check found: the line, from 0, and the byte of it where it stands, what it is, and its length and shape,
// never its text.
type Finding struct {
	Line, Offset, Length int
	Matcher, Shape       string
}

// The matchers of a Finding besides those of package scan.
const (
	matchHex    = "hex"    // digits written as a MAC address, a UUID or a longer or shorter number is
	matchLabel  = "field"  // the value of a field whose name says that it identifies
	matchLoose  = "label"  // the value after such a name inside another text
	matchHost   = "host"   // a URL, an address of mail, or a name with dots as a host's is
	matchUnread = "unread" // text that no reader knows
)

// The search of Check, which is wider than the shapes that are replaced: whatever is in groups of digits, or in one run.
var (
	checkHex = regexp.MustCompile(`(?i)[0-9a-f]{12,}|[0-9a-f]{8}(?:[-_:][0-9a-f]{4}){3}[-_:][0-9a-f]{12}|` +
		`[0-9a-f]{4}(?:(?:-[0-9a-f]{4}){2,}|(?:\.[0-9a-f]{4}){2,}|(?::[0-9a-f]{4}){3,})|[0-9a-f]{2}(?:(?:-[0-9a-f]{2}){5,}|` +
		`(?::[0-9a-f]{2}){5,}|(?:\.[0-9a-f]{2}){5,}|(?:_[0-9a-f]{2}){5,}|(?: [0-9a-f]{2}){5,})`)
	checkAddr  = regexp.MustCompile(`(?i)[0-9a-f]{1,4}(?::[0-9a-f]{0,4}){2,7}`)
	checkWords = regexp.MustCompile(`(?i)\bserial ?number$|^serial$|^\[(?:sn|y.|na|v.|z.|mn)\]|\basset|service tag|uuid|` +
		`guid$|^mac address$|` +
		`host ?name|wwid|nqn$|^ip$|remoteip|ipv[46] (?:redfish service )?address$|(?-i:^signature$)|^label$|^string [0-9]|` +
		`^option [0-9]|^location in chassis$`)
	checkLine    = regexp.MustCompile(`^\t*([^:\t][^:]*):[ \t]*(.*?)[ \t]*$`)
	checkMember  = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"[ \t]*:[ \t]*("(?:[^"\\]|\\.)*"|-?[0-9][0-9.eE+-]*)`)
	checkSerial  = regexp.MustCompile(`^\tCapabilities: \[[^\]]*\][ \t]*Device Serial Number[ \t]+(.*?)[ \t]*$`)
	checkVersion = regexp.MustCompile(`(?i)version|revision|firmware|^\[rm\]`)
	checkCount   = regexp.MustCompile(`^(?:size|capacity|clock|width)$`)
	// checkHalves is a number written in two halves, or as three groups with colons.
	checkHalves = regexp.MustCompile(`(?i)[0-9a-f]{8}[-:][0-9a-f]{8}|[0-9a-f]{6}[-:][0-9a-f]{6}|[0-9a-f]{4}(?::[0-9a-f]{4}){2}`)
	// checkNumbers are the long numbers that are no machine's own, by the names of their fields.
	checkNumbers = map[string]*regexp.Regexp{
		"ID":           regexp.MustCompile(`^(?:[0-9A-F]{2} ){7}[0-9A-F]{2}$`),
		"Base Address": regexp.MustCompile(`^0x0{12}[0-9A-F]{4} \(I/O\)$`),
		"Manufacturer": checkMaker, "vendor": checkMaker,
	}
	checkMaker = regexp.MustCompile(`^(?:[0-9A-F]{2,10}0{6,}|[0-9A-F]{4}0000[0-9A-F]{4})$`)
	checkGone  = regexp.MustCompile(`<redacted:[0-9]+>`)
	checkDrawn = regexp.MustCompile(`(?i)^(?:serial-[0-9a-f]{6}-[0-9a-f]{6}|` +
		`host-[0-9a-f]{8}(?:\.dom-[0-9a-f]{8}\.invalid)?\.?)$`)
	checkSlot = regexp.MustCompile(`(?i)^(?:(?:[a-z0-9]{0,2}|slot|pcie|ocp|riser|bay|nic|nvme|mezz|mezzanine|lom|gpu|cpu|` +
		`node|onboard|internal|external|left|right|top|bottom|front|rear|upper|lower|port)[0-9]{0,4}(?:[ \t_.:#-]+|$))*$`)
	// checkLabel, checkMarked and checkJoined are a name that identifies inside a text, with what is after it. Of the names in
	// the first, those in its first group are other words too.
	checkLabel = regexp.MustCompile(`(?:(?i:^|[^0-9a-z])(?i:[a-z]?s/?n(?:[ _-]?(?:number|num|no|nr|id)\b\.?)?|` +
		`(?:svc|service)[ _-]?tag|(serial(?:[ _-]?(?:number|num|no|nr|id)\b\.?)?|asset(?:[ _-]?(?:tag|number|no|id)\b\.?)?|` +
		`host(?:[ _-]?name)?|user(?:[ _-]?(?:name|id))?|owner))|[a-z](?:S/?N|Serial ?(?:N(?:umber|o))?|AssetTag|ServiceTag))` +
		`([ \t]+(?:is|are))?([ \t:#=]+)["'(\[{]*([^\s,;()\[\]{}"'|]+)`)
	checkMarked = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(?:(tag)|pass(?:word|wd|phrase)|pwd?|secret)[ \t]*[:#=][ \t:#=]*` +
		`["'(\[{]*([^\s,;()\[\]{}"'|]+)`)
	checkJoined = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(?:[a-z]?s/?n([0-9a-z]{7,})|(?:svc|service)[ _-]?tag([0-9a-z]{5,})|` +
		`asset([0-9][0-9a-z]{4,})|(?:[a-z]?s/?n|serial)[_-]([0-9a-z]*[0-9][0-9a-z]*))`)
	checkMore   = regexp.MustCompile(`^(?:[ \t]*[,;&/][ \t]*|[ \t]+and[ \t]+)([^\s,;&/()\[\]{}"'|]+)`)
	checkURL    = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]+://[^\s"'<>]+`)
	checkMail   = regexp.MustCompile(`(?i)[^\s@,;:<>()/"']+@[a-z0-9.-]*[g-z][a-z0-9.-]*`)
	checkDotted = regexp.MustCompile(`(?:[a-zA-Z0-9_-]+\.)+[a-zA-Z0-9_-]+`)
	checkTop    = regexp.MustCompile(`\.-*[a-zA-Z]-*[a-zA-Z][a-zA-Z-]*$`)
	checkNumber = regexp.MustCompile(`^(?:[0-9_-]+\.)+[a-zA-Z-]+$`)
	checkFile   = regexp.MustCompile(`(?i)\.ko(?:\.(?:xz|gz|zst))?$|\.auto$|^(?:mkfs\.fat|mount\.(?:fstype|options)|` +
		`access\.bus|co\.ltd|amazon\.com|cxl\.(?:io|mem|cache))$`)
	// checkIDs are what lspci writes after the name of a device.
	checkIDs  = regexp.MustCompile(`^[0-9a-f]{4}(?::[0-9a-f]{4})?\]`)
	checkFull = regexp.MustCompile(`(?:^|_)(?:host-[0-9a-f]{8}\.)?dom-[0-9a-f]{8}\.invalid$`)
	// checkNet is the name of an interface that a site gave.
	checkNet = regexp.MustCompile(`/(?:(?:net|brif)/(?:(?:upper|lower|slave)_)?|(?:upper|lower|slave)_)([^/]+)`)
	checkIf  = regexp.MustCompile(`^(?:lo|docker0|bonding_masters|(?:eth|ib|usb|bond|virbr)[0-9]+(?:\.[0-9]{1,4})?|(?:en|ib|` +
		`wl)[a-zA-Z]?[0-9][0-9a-zA-Z]*(?:\.[0-9]{1,4})?|` +
		`enx[0-9a-fA-F]{12}(?:\.[0-9]{1,4})?|(?:pci)?[0-9a-f]{4,8}:[0-9a-f]{2}(?::[0-9a-f]{2}\.[0-7])?)$`)
	// checkFabric is the name of an InfiniBand device, and checkDriver one that begins as its driver's do.
	checkFabric = regexp.MustCompile(`/infiniband/([^/]+)`)
	checkDriver = regexp.MustCompile(`^(?:(?:mlx[45]|irdma|bnxt_re|hfi1|qib|efa|rxe|siw|hns|qedr|erdma|mana|cxgb4|i40iw|ionic|` +
		`mthca|ocrdma|usnic|vmw_pvrdma)[a-z_]{0,6}[0-9]+|(?:ib|roce|rdma)[px][0-9a-fsp]+)$`)
	// checkRoot is the first node of lshw's, which has the name of the host.
	checkRoot = regexp.MustCompile(`"id"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

// checkPunct says nothing beside a redaction.
const checkPunct = " \t!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// Check is what an output still holds, or an input: each number and address that is no pseudonym, each value of a field that
// identifies or is never kept which is no pseudonym, placeholder or redaction, and all that no reader knows. It knows no
// original.
func Check(tool Tool, data []byte, listed func(string) bool) ([]Finding, error) {
	var out, left []Finding
	starts := []int{0}
	for i, b := range data {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	err := split(tool, data, func(p part) {
		if p.kind == fixed || p.kind.isText() {
			return
		}
		v := valueOf(p, data)
		if replaced(p, v, listed) {
			return
		}
		line, _ := slices.BinarySearch(starts, p.at+1)
		f := Finding{line - 1, p.at - starts[line-1], len(v), matchUnread, shapeOf(v)}
		if p.kind == unread {
			out = append(out, f)
			return
		}
		if f.Matcher = matchLabel; p.quoted {
			f.Offset++
		}
		left = append(left, f)
	})
	if err != nil {
		return nil, err
	}
	if m := checkRoot.FindSubmatchIndex(data); m != nil && tool == LSHW && bytes.Count(data[:m[0]], []byte("{")) == 1 {
		line, _ := slices.BinarySearch(starts, m[2]+1)
		for _, f := range checkValue("host name", string(data[m[2]:m[3]]), m[2]-starts[line-1], listed) {
			f.Line = line - 1
			out = append(out, f)
		}
	}
	title := ""
	for n, raw := range bytes.Split(data, []byte("\n")) {
		line := strings.TrimSuffix(string(raw), "\r")
		if tool == DMIDecode && line != "" && line[0] != '\t' {
			title = line
		}
		for _, f := range checkText(tool, title, line, listed) {
			f.Line = n
			out = append(out, f)
		}
	}
	found := map[int][]Finding{}
	for _, f := range out {
		found[f.Line] = append(found[f.Line], f)
	}
	for _, f := range left { // but what is found by itself already
		if !slices.ContainsFunc(found[f.Line], func(o Finding) bool {
			return o.Offset <= f.Offset && f.Offset+f.Length <= o.Offset+o.Length
		}) {
			out = append(out, f)
		}
	}
	return out, nil
}

// replaced says whether nothing of the value v of a part that is never kept is left as it came.
func replaced(p part, v string, listed func(string) bool) bool {
	if strings.Trim(checkGone.ReplaceAllString(v, ""), checkPunct) == "" {
		return true
	}
	switch p.kind {
	case field:
		return placeholder(listed, p.class, v) || pseudonym(v)
	case unsure:
		return pseudonym(v) || p.place == "physical slot" && checkSlot.MatchString(sysDrawn.ReplaceAllString(v, ""))
	}
	return false
}

// pseudonym says whether v is one, or a number in any notation that names nothing.
func pseudonym(v string) bool {
	d := hwid.Hex(v)
	return checkDrawn.MatchString(v) || checkFull.MatchString(v) || drawnAddress(v) ||
		drawnHex(d) && strings.Trim(lower(v), "0123456789abcdef:-_.") == ""
}

// checkText is what one line holds. The strings of a line of JSON are read one by one, with the name before each.
func checkText(tool Tool, title, line string, listed func(string) bool) []Finding {
	var out []Finding
	add := func(name, v string, at int) {
		out = append(out, checkValue(name, v, at, listed)...)
	}
	if tool != LSHW {
		if m := checkSerial.FindStringSubmatchIndex(line); m != nil {
			add("serial", line[m[2]:m[3]], m[2])
			return out
		}
		if m := checkLine.FindStringSubmatchIndex(line); m != nil && tool != SysDevices {
			add("", line[:m[3]], 0)
			name := line[m[2]:m[3]]
			switch {
			case name == "Location" && title == "System Power Supply":
				name = "Location In Chassis"
			case tool != DMIDecode && line[0] != '\t':
				name = nameFunction
			}
			add(name, line[m[4]:m[5]], m[4])
			return out
		}
		add("", line, 0)
		if tool == SysDevices {
			for _, m := range checkNet.FindAllStringSubmatchIndex(line, -1) {
				if name := line[m[2]:m[3]]; !checkIf.MatchString(name) && !sysDrawn.MatchString(name) {
					add("host name", name, m[2])
				}
			}
			for _, m := range checkFabric.FindAllStringSubmatchIndex(line, -1) {
				if name := line[m[2]:m[3]]; !checkDriver.MatchString(name) && !sysDrawn.MatchString(name) {
					add("host name", name, m[2])
				}
			}
		}
		return out
	}
	last := 0
	for _, m := range checkMember.FindAllStringSubmatchIndex(line, -1) {
		if gap := line[last:m[0]]; strings.Contains(gap, `"`) {
			add("", gap, last)
		}
		last = m[1]
		name, value := checkUnquote(line[m[2]-1:m[3]+1]), line[m[4]:m[5]]
		add("", name, m[2])
		if value[0] == '"' {
			add(name, checkUnquote(value), m[4]+1)
		} else if !checkCount.MatchString(name) {
			add(name, value, m[4])
		}
	}
	add("", checkUnquote(`"`+strings.Trim(strings.TrimSpace(line[last:]), `",`)+`"`), last)
	return out
}

func checkUnquote(raw string) string {
	if v, err := jsontext.AppendUnquote(nil, raw); err == nil {
		return string(v)
	}
	return raw
}

func checkValue(name, v string, at int, listed func(string) bool) []Finding {
	var out []Finding
	found := func(i, j int, matcher string) {
		out = append(out, Finding{Offset: at + i, Length: j - i, Matcher: matcher, Shape: shapeOf(v[i:j])})
	}
	if form := checkNumbers[name]; form != nil && form.MatchString(v) {
		return nil
	}
	ofVersion := checkVersion.MatchString(name)
	// Half of a drawn address looks like another number.
	digits := checkAddr.ReplaceAllStringFunc(v, func(a string) string {
		if drawnAddress(a) {
			return strings.Repeat("x", len(a))
		}
		return a
	})
	for _, m := range checkHex.FindAllStringIndex(digits, -1) {
		t := v[m[0]:m[1]]
		if drawnHex(hwid.Hex(t)) || ofVersion && strings.Trim(t, "0123456789") == "" ||
			strings.HasPrefix(name, "[PN]") && (m[0] > 0 && alnum(v[m[0]-1]) || m[1] < len(v) && alnum(v[m[1]])) {
			continue
		}
		found(m[0], m[1], matchHex)
	}
	for _, m := range checkHalves.FindAllStringIndex(digits, -1) {
		inside := slices.ContainsFunc(out, func(f Finding) bool { return f.Offset <= at+m[0] && at+m[1] <= f.Offset+f.Length })
		if apart(v, m[0], m[1]) && !drawnHex(hwid.Hex(v[m[0]:m[1]])) && !inside {
			found(m[0], m[1], matchHex)
		}
	}
	for _, m := range scan.Matched(v, strings.HasPrefix(v, sysRoot)) {
		if m.Matcher == scan.MAC || m.Matcher == scan.UUID || m.Matcher == scan.Hex || m.Matcher == scan.IPv4 && ofVersion {
			continue
		}
		// So few digits, as in ::1, are of a register or of a class of address.
		if m.Matcher == scan.IPv6 && len(hwid.Hex(m.Text)) <= 4 {
			continue
		}
		found(m.At, m.At+len(m.Text), m.Matcher)
	}
	if len(out) == 0 {
		checkLoose(v, name != nameFunction && name != "Subsystem", listed, found)
	}
	if len(out) == 0 && name == "Physical Slot" && !checkSlot.MatchString(sysDrawn.ReplaceAllString(v, "")) {
		found(0, len(v), matchLabel)
	}
	if len(out) == 0 && checkWords.MatchString(name) && !placeholder(listed, anyShape, v) && !pseudonym(v) {
		found(0, len(v), matchLabel)
	}
	return out
}

// nameFunction is for the line of a function, which has no name.
const nameFunction = "function"

// checkLoose finds a value after a name that identifies, a URL and a host's name, wherever in a text they stand. Hosts says
// whether a name with dots may be a host's.
func checkLoose(v string, hosts bool, listed func(string) bool, found func(i, j int, matcher string)) {
	left := func(i, j int, matcher string) {
		word := strings.TrimRight(v[i:j], ".:")
		if strings.Trim(checkGone.ReplaceAllString(word, ""), checkPunct) == "" || pseudonym(word) ||
			placeholder(listed, anyShape, word) {
			return
		}
		found(i, i+len(word), matcher)
	}
	for at := 0; at < len(v); {
		m := checkLabel.FindStringSubmatchIndex(v[at:])
		if m == nil {
			break
		}
		sep, i, j := v[at+m[6]:at+m[7]], at+m[8], at+m[9]
		word := strings.TrimRight(v[i:j], ".:")
		ids := v[i-1] == '[' && checkIDs.MatchString(v[i:])
		ordinal := len(word) <= 3 && strings.Trim(word, "0123456789") == ""
		other := ownWords(word) || m[2] >= 0 && len(word) == 1 || m[4] >= 0 && digitsIn(word) == 0
		if at = i; ids || ordinal || !strings.ContainsAny(sep, ":#=") && other {
			continue
		}
		left(i, j, matchLoose)
		for {
			more := checkMore.FindStringSubmatchIndex(v[j:])
			if more == nil || !another(word, v[j+more[2]:j+more[3]]) {
				break
			}
			left(j+more[2], j+more[3], matchLoose)
			j += more[3]
		}
	}
	for _, m := range checkMarked.FindAllStringSubmatchIndex(v, -1) {
		word := strings.TrimRight(v[m[4]:m[5]], ".:")
		if n := digitsIn(word); m[2] >= 0 && n >= 4 || m[2] < 0 && !ownWords(word) && (n < len(word) || n > 3) {
			left(m[4], m[5], matchLoose)
		}
	}
	bare := sysDrawn.ReplaceAllStringFunc(v, func(p string) string { return strings.Repeat(" ", len(p)) })
	for _, m := range checkJoined.FindAllStringSubmatchIndex(bare, -1) {
		for g, digits := range map[int]int{1: 4, 2: 1, 3: 4, 4: 1} {
			i, j := m[2*g], m[2*g+1]
			if i >= 0 && j-i >= 5 && digitsIn(v[i:j]) >= digits {
				left(i, j, matchLoose)
			}
		}
	}
	if strings.Contains(v, "://") { // the lines of a listing are millions
		for _, m := range checkURL.FindAllStringIndex(v, -1) {
			left(m[0], m[1], matchHost)
		}
	}
	if strings.Contains(v, "@") {
		for _, m := range checkMail.FindAllStringIndex(v, -1) {
			left(m[0], m[1], matchHost)
		}
	}
	if !hosts {
		return
	}
	for _, m := range checkDotted.FindAllStringIndex(v, -1) {
		if word := v[m[0]:m[1]]; checkTop.MatchString(word) && !checkNumber.MatchString(word) && !checkFile.MatchString(word) {
			left(m[0], m[1], matchHost)
		}
	}
}

func drawnAddress(v string) bool {
	a, _, _, ok := identity.ParseAddr(v)
	return ok && (identity.DrawnAddr(a) || identity.Kept(a))
}

// drawnHex says whether digits are those of a pseudonym, or name nothing: all zeros or ones.
func drawnHex(d string) bool {
	const mark = "5a"
	switch {
	case strings.Trim(d, "0") == "" || strings.Trim(d, "f") == "":
		return d != ""
	case len(d) == 12:
		return d[6:8] == mark
	case len(d) == 16:
		return d[10:12] == mark || d[:8] == markedID
	case len(d) == 32:
		return d[:8] == markedID
	case len(d) == 40:
		return d[34:36] == mark && (d[8:24] == "fe80000000000000" || d[8:24] == markedID+markedID) || d[24:32] == markedID
	}
	return false
}
