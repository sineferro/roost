// SPDX-License-Identifier: BSD-3-Clause

package scan

// Shape is a text with its letters told as A and a, its digits as 9, and any byte that is not printable ASCII as ?, so
// that a report can show the form of what it must not quote.
func Shape(v string) string {
	b := []byte(v)
	for i, c := range b {
		switch {
		case c >= '0' && c <= '9':
			b[i] = '9'
		case c >= 'a' && c <= 'z':
			b[i] = 'a'
		case c >= 'A' && c <= 'Z':
			b[i] = 'A'
		case c < ' ' || c > '~':
			b[i] = '?'
		}
	}
	return string(b)
}
