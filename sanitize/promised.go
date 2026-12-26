// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

// promise is what a member that a keep rule names is to hold.
type promise int

const (
	promiseText promise = iota // anything a maker writes
	promiseVersion
	promiseID   // a version, or a GUID that all units of a product have
	promisePart // a part's number or a model's
	promiseDigest
)

var promises = map[string]promise{
	"AdditionalVersions": promiseVersion, "SoftwareId": promiseID,
	"Model": promisePart, "SKU": promisePart, "PartNumber": promisePart, "SparePartNumber": promisePart,
	"Digest": promiseDigest, "Hash": promiseDigest, "HashValue": promiseDigest, "Measurement": promiseDigest,
	"MeasurementSummary": promiseDigest, "OAuthServiceSigningKeys": promiseDigest, "SignatureString": promiseDigest,
	"Thumbprint": promiseDigest, "UefiSignatureOwner": promiseDigest,
}

// promiseOf is what the innermost member of path that promises something promises.
func promiseOf(path []string, index []bool) promise {
	for i := len(path) - 1; i >= 0; i-- {
		if index[i] {
			continue
		}
		if p, ok := promises[path[i]]; ok {
			return p
		}
		if strings.HasSuffix(path[i], "Version") {
			return promiseVersion
		}
	}
	return promiseText
}

// unitIn says which shapes are one unit's in a member that a keep rule names and that promises p. A version may be written as
// an address or a digest is, but never with a colon between pairs, as a MAC address is, or groups, as a GUID is. A PCI device's
// four IDs, which tell a product, have a GUID's groups, so one in groups is looked for in a version alone.
func unitIn(p promise) func(scan.Found) bool {
	const inPairs, inGroups = 23, 19
	return func(m scan.Found) bool {
		if p == promiseDigest || !strings.Contains(m.Text, ":") {
			return false
		}
		return m.Matcher == scan.MAC || m.Matcher == scan.Hex &&
			(len(m.Text) == inPairs || len(m.Text) == inGroups && p == promiseVersion)
	}
}

var (
	digest  = regexp.MustCompile(`^(?:(?i:sha|md)-?[0-9]{1,3}[:=-])?(?:[0-9A-Fa-f][ :-]?){16,}$`)
	encoded = regexp.MustCompile(`^[A-Za-z0-9+/_-]{24,}={0,2}$`)
	commit  = regexp.MustCompile(`^(?:g|0x)?[0-9a-f]{7,40}$`)
	// codeBytes are the signs a version or a part number is written with.
	codeBytes = " \t_-+/:.,()~"
)

// releaseWords are the words of versions that the vocabulary lacks.
var releaseWords = map[string]bool{"alpha": true, "beta": true, "build": true, "candidate": true, "debug": true,
	"dirty": true, "final": true, "prod": true, "production": true, "preempt": true, "stable": true, "uefi": true, "vbios": true}

const (
	// longRun is the digits in a row that are no part's or version's, unless they are a date.
	longRun = 8
	// longWord is the capitals alone that are no part's suffix.
	longWord = 6
	// longVersion is the letters and digits in one that are no version, when they change about as a serial number's do.
	longVersion = 10
)

// plainly says whether v is plainly what p promises, and so tells of a product alone. A serial number written where a part's
// is cannot be told from one.
func (s *scanner) plainly(p promise, v string) bool {
	switch {
	case p == promiseText, besideName(v):
		return false
	}
	switch p {
	case promiseID:
		return guidForm.MatchString(v) || s.plainly(promiseVersion, v)
	case promiseDigest:
		return digest.MatchString(v) || encoded.MatchString(v) && strings.ContainsAny(v, "0123456789") &&
			v != strings.ToLower(v) &&
			v != strings.ToUpper(v)
	}
	if strings.ContainsFunc(v, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(codeBytes, r)
	}) || slices.ContainsFunc(scan.Matched(v, false), func(m scan.Found) bool { return !s.guards.skip(v, m) }) {
		return false
	}
	// A version may be written as an address is, and a part number is not.
	if p == promisePart && holdsAddr(v) {
		return false
	}
	for _, tok := range alnumRuns(v) {
		if commit.MatchString(tok) && strings.ContainsAny(tok, "0123456789") && strings.Trim(tok, "0123456789") != "" {
			continue
		}
		changes, longest := changesIn(tok)
		if longest >= longRun && !strings.HasPrefix(tok, "20") || p == promiseVersion &&
			(changes >= 3 && len(tok) >= longVersion || changes >= 4 && tok == strings.ToLower(tok)) {
			return false
		}
		for _, w := range rules.Words(tok) {
			code := w[0] >= '0' && w[0] <= '9' || changes > 0 && tok == strings.ToUpper(tok) ||
				tok == strings.ToUpper(tok) && len(w) < longWord
			// Beside a number, a word such as node makes the name of a machine.
			if !code && !releaseWords[w] && !rules.Ordinary(w+"1") {
				return false
			}
		}
	}
	return true
}

// alnumRuns are the runs of letters and digits in v.
func alnumRuns(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// changesIn is how often tok goes from letters to digits or back, and the most digits it holds in a row.
func changesIn(tok string) (changes, longest int) {
	run, was := 0, false
	for i, r := range tok {
		is := unicode.IsDigit(r)
		if i > 0 && is != was {
			changes++
		}
		if was = is; !is {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return changes, longest
}

func digitsOnly(v string) bool { return strings.Trim(v, "0123456789") == "" }

// componentName says whether v is made of the vocabulary's words, of short ones and of short numbers, as a component's name.
func componentName(v string) bool { return rules.Ordinary(v) && !numbered(v) && !besideName(v) }

// numbered says whether v holds a long number, or letters and digits in turns, as a serial number does.
func numbered(v string) bool {
	return slices.ContainsFunc(alnumRuns(v), func(tok string) bool {
		changes, longest := changesIn(tok)
		return longest >= 5 || changes >= 3 && len(tok) >= 6
	})
}
