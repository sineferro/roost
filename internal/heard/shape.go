// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// shape is text taken apart: what stands before, between and after its numbers, and the numbers, in order. A number is a word
// of its own: the digits in a name such as P1V8 tell what a sensor is, and stay.
func shape(text string) (pieces, numbers []string) {
	from := 0
	for i := 0; i < len(text); {
		if n := number(text, i); n > 0 {
			pieces, numbers = append(pieces, text[from:i]), append(numbers, text[i:i+n])
			i += n
			from = i
			continue
		}
		i++
	}
	return append(pieces, text[from:]), numbers
}

// number is the length of the number that begins at i, 0 where none does.
func number(text string, i int) int {
	if i > 0 && (inWord(text[i-1]) || (text[i-1] == '.' || text[i-1] == '-' || text[i-1] == '+') && i > 1 && inWord(text[i-2])) {
		return 0
	}
	end := i
	if text[end] == '-' || text[end] == '+' {
		end++
	}
	digits := func() bool {
		from := end
		for end < len(text) && text[end] >= '0' && text[end] <= '9' {
			end++
		}
		return end > from
	}
	if !digits() {
		return 0
	}
	if end+1 < len(text) && text[end] == '.' && text[end+1] >= '0' && text[end+1] <= '9' {
		end++
		digits()
	}
	after := text[end:]
	if len(after) > 0 && inWord(after[0]) || len(after) > 1 && (after[0] == '.' || after[0] == '-') && inWord(after[1]) {
		return 0
	}
	return end - i
}

func inWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// fill is the text of a shape's pieces with what names each of its numbers between them.
func fill(pieces, names []string) string {
	var out strings.Builder
	for i, piece := range pieces {
		out.WriteString(piece)
		if i < len(names) {
			out.WriteString(names[i])
		}
	}
	return out.String()
}

// near says whether a reading shows the value that a signal was set to, as finely as a sensor may.
func near(reading, value float64) bool {
	return math.Abs(reading-value) <= max(math.Abs(value)/200, 0.05)
}

// decimals is how a number is written: "" for a whole one, else a colon and its decimals.
func decimals(n string) string {
	if _, after, ok := strings.Cut(n, "."); ok {
		return ":" + strconv.Itoa(len(after))
	}
	return ""
}

// words is text in lower case with one _ for all that stands between letters and digits, and one at each end, so that a
// sensor is found in a text that spells its name in another way.
func words(text string) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return "_" + strings.Join(fields, "_") + "_"
}
