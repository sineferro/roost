// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import "strings"

const (
	keyBegin = "-----BEGIN "
	keyEnd   = "-----END "
	keyLabel = "PRIVATE KEY-----"
)

// afterKeys are places at their offsets once the keys, each a span of the text they were found in, are redacted;
// one inside a key is gone with it.
func afterKeys(places []leftover, keys [][2]int) []leftover {
	var out []leftover
	for _, l := range places {
		shift, inside := 0, false
		for _, k := range keys {
			if l.at+len(l.text) > k[0] && l.at < k[1] {
				inside = true
			} else if k[1] <= l.at {
				shift += len(redaction(k[1]-k[0])) - (k[1] - k[0])
			}
		}
		if !inside {
			l.at += shift
			out = append(out, l)
		}
	}
	return out
}

// redactKeys is s with each PEM block of a private key, found wherever its BEGIN line starts, or the rest of s
// from one never ended, redacted; keys are their spans in s.
func redactKeys(s string) (out string, keys [][2]int) {
	if !strings.Contains(s, keyLabel) {
		return s, nil
	}
	var b strings.Builder
	last := 0
	for at := 0; ; {
		i := strings.Index(s[at:], keyBegin)
		if i < 0 {
			break
		}
		i += at
		eol := strings.Index(s[i+len(keyBegin):], "-----")
		if eol < 0 {
			break
		}
		label := s[i+len(keyBegin) : i+len(keyBegin)+eol+5]
		if !strings.HasSuffix(label, keyLabel) || strings.ContainsAny(label, "\n") {
			// A key's BEGIN may stand anywhere after a BEGIN that is no key's, even inside its line.
			at = i + 1
			continue
		}
		at = i + len(keyBegin) + eol + 5
		end := len(s)
		if k := strings.Index(s[at:], keyEnd+label); k >= 0 {
			end = at + k + len(keyEnd) + len(label)
		}
		b.WriteString(s[last:i])
		b.WriteString(redaction(end - i))
		last, at = end, end
		keys = append(keys, [2]int{i, end})
	}
	if last == 0 {
		return s, nil
	}
	b.WriteString(s[last:])
	return b.String(), keys
}
