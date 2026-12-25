// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"strings"
	"sync"
)

// valueWords are words of the values that the tools print for every machine, which no list of theirs here has.
const valueWords = `advanced agent available bios bridge central chassis critical cooling ddr ddr4 ddr5 default dimm disk
	ethernet example fan generation inc legacy linux loopback motherboard mount none ok other out populated rack registered
	root safe server switch synchronous system tb tower uefi unknown volatile yes`

// wordGap says whether a byte of a text in lower case stands between words.
func wordGap(r rune) bool { return r < 0x80 && (r < '0' || r > '9') && (r < 'a' || r > 'z') }

// outputWord says whether each word of v is one that the tools print of any machine: of a label of theirs, or of the kernel's.
func outputWord(v string) bool {
	some := false
	for w := range strings.FieldsFuncSeq(lower(v), wordGap) {
		if some = true; !outputWords()[w] {
			return false
		}
	}
	return some
}

var outputWords = sync.OnceValue(func() map[string]bool {
	set := wordSet(valueWords)
	add := func(label string) {
		for _, w := range strings.FieldsFunc(lower(label), wordGap) {
			set[w] = true
		}
	}
	for _, words := range []map[string]bool{sysWords, labelWords, dmiTitles, dmiKept, registers, registersDropped, vpdLines} {
		for w := range words {
			add(w)
		}
	}
	for _, labels := range []map[string]rule{dmiFields, lspciLabels, lshwNode, lshwSettings} {
		for l := range labels {
			add(l)
		}
	}
	return set
})
