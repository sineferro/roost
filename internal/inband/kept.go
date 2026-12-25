// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"strings"
)

// Kept is a text that an output holds as a tool printed it, but for what was replaced in it: the field it stands in, the text
// and its length, and how often it was met.
type Kept struct {
	Field, Text   string
	Length, Count int
}

const (
	// maxKept bounds the texts that are told of a file, and maxKeptBytes all their bytes.
	maxKept      = 1000
	maxKeptBytes = 1 << 20
)

// ownPlaces are the parts whose text a tool or the kernel makes by itself, each with the form that the text has, or with none
// where the reader holds it to one or it is of registers. What a maker or a site can write is none of them, whatever the name
// of the field.
var ownPlaces = map[Tool]map[string]*regexp.Regexp{
	LSPCI:        lspciPlaces,
	LSPCIVerbose: lspciPlaces,
	LSHW:         {"class": nil, "handle": nil, "physid": nil, "businfo": nil, "units": nil, "dev": nil},
	SysDevices:   {"component": nil, "name": nil},
}

// writtenPlaces are the fields whose text a maker or a site writes. All of it is for a person to read, however much it looks like
// a tool's: a host's name may be made of the kernel's words, and a serial number end as a size does.
var writtenPlaces = map[Tool]map[string]bool{
	LSPCI:        lspciWritten,
	LSPCIVerbose: lspciWritten,
	LSHW:         wordSet("description product subproduct vendor subvendor version slot sku family firmware logicalname"),
	DMIDecode: wordSet("vendor version manufacturer family name description location locator designation revision chemistry",
		"release date", "product name", "sku number", "part number", "model part number", "bank locator", "firmware version",
		"firmware revision", "firmware id", "firmware component name", "socket designation", "reference designation",
		"internal reference designator", "external reference designator", "sbds version", "sbds chemistry",
		"currently installed language", "installable languages items", "lowest supported firmware version"),
}

var lspciWritten = wordSet("subsystem devicename", "physical slot")

// lspciPlaces are the lines that lspci makes of registers.
var lspciPlaces = map[string]*regexp.Regexp{
	"register": nil, "memory": nil, "control": lspciFlags, "status": lspciFlags, "secondary status": lspciFlags,
	"bridgectl": lspciFlags,
	"interrupt": regexp.MustCompile(`^pin [A-D?] (?:disabled|routed to IRQ [0-9]{1,5})$`),
	"bus": regexp.MustCompile(`^primary=[0-9a-f]{2}, secondary=[0-9a-f]{2}, subordinate=[0-9a-f]{2}, ` +
		`sec-latency=[0-9]{1,3}$`),
	"latency": regexp.MustCompile(`^[0-9]{1,3}(?: \((?:[0-9]{1,5}ns (?:min|max)(?:, |\)))+)?` +
		`(?:, Cache Line Size:? [0-9]{1,4} bytes)?$`),
}

var lspciFlags = regexp.MustCompile(`^(?:(?:(?:I/O|Mem|BusMaster|SpecCycle|MemWINV|VGASnoop|ParErr|Stepping|<?SERR|FastB2B|` +
	`DisINTx|Cap|66MHz|UDF|[<>]TAbort|<?MAbort|>SERR|<PERR|INTx|Parity|NoISA|VGA|VGA16|>Reset)[+-]|` +
	`DEVSEL=(?:fast|medium|slow|\?\?))(?: |$))+$`)

// unitWords are the units of the numbers that the tools print.
var unitWords = wordSet("a b bit bits byte bytes c deg gb ghz gt hz k kb kib ma mb mhz mib ms mt mv mw mwh s t tb v w x")

var (
	// shortNumber is one that holds too little to tell one machine from others.
	shortNumber = regexp.MustCompile(`^(?:[0-9]{1,3}|0x[0-9a-f]{1,4}|[0-9]{1,3}x[0-9]{0,3}|x[0-9]{1,3})$`)
	measure     = regexp.MustCompile(`^[0-9]{1,7}(?:\.[0-9]{1,3})? ?(?:[kmgt]?b|[kmg]hz|[mg]t/s|m[avw]|mwh|v|w|rpm|bytes?)$`)
	// telling are the words beside which even a short number may be a part of what tells a machine or its place.
	telling = wordSet("asset mac no number rack serial service sn tag")
)

// free says whether a person is to read a text that was kept: one that a maker or a site wrote, and any other that holds a word
// that is none of the tools' own, or a number that could be of one machine alone.
func free(tool Tool, place, out string) bool {
	if form, own := ownPlaces[tool][place]; own && (form == nil || form.MatchString(out)) {
		return false
	}
	if written := writtenPlaces[tool]; written[place] || written[strings.TrimSuffix(place, " items")] ||
		strings.HasPrefix(place, "vpd ") {
		left := strings.TrimSpace(looseSerial.ReplaceAllString(checkGone.ReplaceAllString(out, ""), ""))
		return strings.Trim(left, checkPunct) != "" && !dmiAbsent[left]
	}
	if strings.Contains(out, "0X") { // no tool prints a register so
		return true
	}
	out = strings.TrimSpace(lower(checkGone.ReplaceAllString(sysDrawn.ReplaceAllString(out, " "), " ")))
	if measure.MatchString(out) {
		return false
	}
	told, digits := false, 0
	for w := range strings.FieldsFuncSeq(out, wordGap) {
		short := shortNumber.MatchString(w)
		if !short && !outputWord(w) && !unitWords[w] {
			return true
		}
		told = told || telling[w]
		if short && !strings.HasPrefix(w, "0x") {
			digits += len(strings.Trim(w, "x"))
		}
	}
	return digits > 3 || told && digits > 0 // short numbers are one that is written in groups
}

// keep tells of a text, and past maxKept or maxKeptBytes counts it under no field.
func (r *Result) keep(told map[[2]string]int, field, text string) {
	key := [2]string{field, text}
	if _, ok := told[key]; !ok && (len(told) >= maxKept || r.keptBytes+len(text) > maxKeptBytes) {
		key = [2]string{}
	}
	if _, ok := told[key]; !ok {
		told[key] = len(r.Kept)
		r.Kept = append(r.Kept, Kept{Field: key[0], Text: strings.ToValidUTF8(key[1], "?"), Length: len(key[1])})
		r.keptBytes += len(key[1])
	}
	r.Kept[told[key]].Count++
}
