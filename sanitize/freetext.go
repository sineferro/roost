// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/libhootl/redact/texturl"
	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

// maxPartition is the bytes after an HD( in which its closing parenthesis, and so its GUID, must stand.
const maxPartition = 256

// blanks part the words of a text.
const blanks = " \t\r\n"

var (
	macArg   = regexp.MustCompile(`(?i)mac *\( *([0-9a-f]{12}) *[,)]`)
	macLabel = regexp.MustCompile(`([A-Za-z]{2,}[0-9]*)(?:\[[0-9]+\])?[ \t]*[:=][ \t]*((?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}|` +
		`[0-9A-Fa-f]{4}\.[0-9A-Fa-f]{4}\.[0-9A-Fa-f]{4}|[0-9A-Fa-f]{12})`)
	macPairs = regexp.MustCompile(`(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}|(?:[0-9A-Fa-f]{2}-){5}[0-9A-Fa-f]{2}`)
)

// apart says whether the pairs at [i, j) of v, joined by their own separator, continue into no letter or digit,
// directly or across that separator, and are no tail or head of an IPv6 address.
func apart(v string, i, j int) bool {
	sep := v[i+2]
	before := i == 0 || !alnum(v[i-1]) && (v[i-1] != sep || i < 2 || !alnum(v[i-2]) && v[i-2] != ':' ||
		sep == ':' && !hwid.EndsAddress(v, i))
	after := j >= len(v) || !alnum(v[j]) && (v[j] != sep || j+1 >= len(v) || !alnum(v[j+1]) && sep != ':')
	return before && after
}

// labelled is each MAC after a label: two or more letters, one of them no hex digit, standing apart from what is
// before them, a colon or an equals sign and any spaces, then twelve hex digits or six pairs, whatever their digits.
func labelled(v string) []string {
	var out []string
	for _, m := range macLabel.FindAllStringSubmatchIndex(v, -1) {
		label, end := v[m[2]:m[3]], m[5]
		if m[2] > 0 && alnum(v[m[2]-1]) || strings.Trim(label, "0123456789abcdefABCDEF") == "" || end < len(v) &&
			(alnum(v[end]) || strings.IndexByte(":-.", v[end]) >= 0 && end+1 < len(v) && alnum(v[end+1])) {
			continue
		}
		out = append(out, v[m[4]:m[5]])
	}
	return out
}

// memberOf is the name of the member a string at path is the value of, or an element of.
func memberOf(path []string, index []bool) string {
	for i := len(path) - 1; i >= 0; i-- {
		if i < len(index) && !index[i] {
			return path[i]
		}
	}
	return ""
}

// shapeMember says whether a member holds text a device path or boot option is written in, which is read for the
// shapes it holds.
func shapeMember(name string) bool {
	n := strings.ToLower(name)
	n = n[strings.LastIndexByte(n, '.')+1:]
	return n == "displayname" || n == "uefidevicepath" || strings.HasPrefix(n, "bootoption")
}

// oemLeaf adds the names of a JSON body's OEM namespaces, the members of its Oem objects, to oem.
func oemLeaf(oem map[string]bool, body []byte) func(rules.Leaf) error {
	return func(s rules.Leaf) error {
		if n := len(s.Names); s.Name && n > 1 && s.Names[n-2] == "Oem" && len(oem) < maxMembers {
			oem[rules.Unquote(body[s.Start:s.End])] = true
		}
		return nil
	}
}

// bootOrder says whether a member holds boot-order strings, where a MAC is written as twelve bare hex digits.
func bootOrder(name string) bool {
	n := strings.ToLower(name)
	return n[strings.LastIndexByte(n, '.')+1:] == "bootorder"
}

// bareMACs is each run of twelve hex digits, a hex letter among them, standing apart from letters and digits as the
// sweep reads them, so each one collected is one the sweep replaces. A group of a GUID, whatever is glued to it, is no MAC.
func bareMACs(v string) []identity.Original {
	var out []identity.Original
	for _, word := range strings.FieldsFunc(v, func(r rune) bool { return !textset.InWord(r) && r != '-' }) {
		groups := strings.Split(word, "-")
		guid := make([]bool, len(groups))
		for k := 0; k+5 <= len(groups); k++ {
			if guidForm.MatchString(strings.Join(groups[k:k+5], "-")) {
				for g := k; g < k+5; g++ {
					guid[g] = true
				}
			}
		}
		for k, tok := range groups {
			if !guid[k] && len(tok) == 12 && strings.Trim(tok, "0123456789abcdefABCDEF") == "" &&
				strings.ContainsAny(tok, "abcdefABCDEF") {
				out = append(out, identity.Original{Class: identity.MAC, Value: tok})
			}
		}
	}
	return out
}

// guidForm is a GUID with its hyphens and nothing around it.
var guidForm = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// freeText is the MACs, IPv4 addresses and partition GUIDs in a text a shape member or a URL holds.
func freeText(v string) []identity.Original {
	var out []identity.Original
	for _, m := range scan.Matched(v, false) {
		switch m.Matcher {
		case scan.MAC:
			// Colon pairs are an IPv6 address's when a group of one stands before them or a colon after them.
			end := m.At + len(m.Text)
			if !strings.Contains(m.Text, ":") || !hwid.EndsAddress(v, m.At) &&
				(end == len(v) || v[end] != ':') {
				out = append(out, identity.Original{Class: identity.MAC, Value: m.Text})
			}
		case scan.IPv4:
			if plain, ok := identity.Unpad(m.Text); ok {
				out = append(out, identity.Original{Class: identity.IP, Value: plain})
			}
		}
	}
	// Six pairs are a MAC whatever their fourth octet, which the scan alone takes for a pseudonym's.
	// A match glued to what is before it may hide one that starts inside it, so the search goes on there.
	for at := 0; at < len(v); {
		loc := macPairs.FindStringIndex(v[at:])
		if loc == nil {
			break
		}
		i, j := at+loc[0], at+loc[1]
		if !apart(v, i, j) {
			at = i + 1
			continue
		}
		out = append(out, identity.Original{Class: identity.MAC, Value: v[i:j]})
		at = j
	}
	for _, m := range macArg.FindAllStringSubmatch(v, -1) {
		out = append(out, identity.Original{Class: identity.MAC, Value: m[1]})
	}
	for _, mac := range labelled(v) {
		out = append(out, identity.Original{Class: identity.MAC, Value: mac})
	}
	for at := 0; ; {
		i := strings.Index(v[at:], "HD(")
		if i < 0 {
			break
		}
		i += at
		at = i + len("HD(")
		window := v[at:min(len(v), i+maxPartition)]
		end := strings.IndexByte(window, ')')
		if end < 0 {
			continue
		}
		if args := strings.Split(window[:end], ","); len(args) >= 3 && guidForm.MatchString(strings.TrimSpace(args[2])) {
			out = append(out, identity.Original{Class: identity.UUID, Value: strings.TrimSpace(args[2])})
		}
	}
	return out
}

// hostOriginal is the original a host names: an address, or a name; none for a host that is neither.
func hostOriginal(h string) (identity.Original, bool) {
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	if h == "" {
		return identity.Original{}, false
	}
	if a, _, _, ok := identity.ParseAddr(h); ok {
		if identity.Kept(a) {
			return identity.Original{}, false
		}
		return identity.Original{Class: identity.IP, Value: h}, true
	}
	if strings.Trim(h, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") != "" ||
		!strings.ContainsAny(h, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") || rules.PublicHost(h) {
		return identity.Original{}, false
	}
	return identity.Original{Class: identity.Name, Value: h}, true
}

// replayed are the query options of the service a relative URL keeps, which replay needs: OData's, named with a
// $, and the service's own that have no $.
var replayed = map[string]bool{"only": true, "excerpt": true, "includeoriginofconditions": true}

// holdsURL says whether a URL could stand in t. Most texts have none, and are told by this much faster than by urlParts.
func holdsURL(t string) bool {
	return strings.IndexByte(t, '/') >= 0 || strings.IndexByte(t, '%') >= 0 || strings.IndexByte(t, '@') >= 0
}

// urlParts are the parts of the URLs in t but the segments of their paths, and the options of a relative URL that replay needs.
func (l *logins) urlParts(t string) iter.Seq[texturl.Part] { return withoutKept(t, l.urls(t)) }

func withoutKept(t string, parts iter.Seq[texturl.Part]) iter.Seq[texturl.Part] {
	return func(yield func(texturl.Part) bool) {
		for p := range parts {
			if p.Kind == texturl.Segment {
				continue
			}
			if p.Relative {
				option := cmp.Or(p.Name, t[p.Start:p.End])
				if strings.HasPrefix(option, "$") || replayed[strings.ToLower(option)] {
					continue
				}
			}
			if !yield(p) {
				return
			}
		}
	}
}

// asRead is a classed original as the sweep reads its value: its URLs' credentials and query values redacted in
// place first, so the sweep replaces the whole value. A certificate and a number hold no URL.
func (l *logins) asRead(o identity.Original) identity.Original {
	if o.Class != identity.Cert && !o.Number {
		o.Value = l.inPlace(o.Value)
	}
	return o
}

// inPlace is t with its URLs' credentials and query values redacted, as the sweep first redacts them.
func (l *logins) inPlace(t string) string {
	if !holdsURL(t) {
		return t
	}
	return (&sweeper{logins: l}).inURLs(t).text
}

// strong says whether a value read from a URL is swept beyond its URL too: eight characters or more, a letter and
// a digit, no number and no word of the vocabulary.
func strong(v string, vocab *dmtf.Names) bool {
	return mixed(v) && !number.MatchString(v) && !vocab.HasFold(v)
}

// loginWords are the passwords that a text is as likely to hold as words, beside those of the vocabulary.
var loginWords = []string{"root", "guest", "public", "private", "administrator", "support", "super", "supervisor", "secret",
	"default", "none", "null", "true", "false", "auto", "changeme"}

// tooCommon says whether a credential's value cannot be told from ordinary text where it stands as a word: one of three
// characters or fewer, a word of the vocabulary, or one of loginWords.
func tooCommon(v string, vocab *dmtf.Names) bool {
	return utf8.RuneCountInString(v) < 4 || vocab.HasFold(v) || slices.Contains(loginWords, strings.ToLower(v))
}

// mixed says whether v is of eight characters or more, a letter and a digit among them.
func mixed(v string) bool { return mixedFrom(v, 8) }

func mixedFrom(v string, least int) bool {
	return utf8.RuneCountInString(v) >= least && strings.ContainsAny(v, "0123456789") && strings.ContainsFunc(v, unicode.IsLetter)
}

// looksSecret says whether a value known to be a password can be told from ordinary text wherever it stands: eight characters or
// more, two or more of lower case, upper case, digits and signs among them, and neither a word of the vocabulary nor plain words.
func looksSecret(v string, vocab *dmtf.Names) bool {
	var lower, upper, digit, sign int
	for _, r := range v {
		switch {
		case unicode.IsDigit(r):
			digit = 1
		case unicode.IsUpper(r):
			upper = 1
		case unicode.IsLetter(r):
			lower = 1
		default:
			sign = 1
		}
	}
	return utf8.RuneCountInString(v) >= 8 && lower+upper+digit+sign >= 2 && !vocab.HasFold(v) &&
		slices.ContainsFunc(strings.Fields(v), func(w string) bool { return !plainWord(w) })
}

// plainWord says whether w is of letters alone, none but the first a capital unless all are.
func plainWord(w string) bool {
	_, first := utf8.DecodeRuneInString(w)
	return !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) }) &&
		(w[first:] == strings.ToLower(w[first:]) || w == strings.ToUpper(w))
}

// minDigits is the fewest digits a credential value of digits alone holds to be swept wherever it appears.
const minDigits = 16

// echoed says whether a credential value is swept wherever it appears, not only redacted where it stands: a strong
// one, or one of digits alone, at least minDigits of them.
func echoed(v string, vocab *dmtf.Names) bool {
	return strong(v, vocab) || longDigits(v)
}

// longDigits says whether v is of digits alone, at least minDigits of them.
func longDigits(v string) bool { return len(v) >= minDigits && strings.Trim(v, "0123456789") == "" }
