// SPDX-License-Identifier: BSD-3-Clause

package sanitize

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
