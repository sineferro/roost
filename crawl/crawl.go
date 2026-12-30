// SPDX-License-Identifier: BSD-3-Clause

// Package crawl holds which links of a Redfish service a capture follows: the paths it starts from, and those it never
// fetches because reading one would act, never end, or end a session. What a link is, and what two spellings of one share,
// are libhootl's package redfish.
package crawl

import (
	"net/url"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redfish"
)

// Seeds are the paths a crawl reads whether linked or not, in this order.
var Seeds = []string{"/redfish", "/redfish/v1/", "/redfish/v1/$metadata", "/redfish/v1/odata", "/redfish/v1/Registries",
	"/redfish/v1/JsonSchemas"}

// MaxLink is the longest link a crawl may fetch.
const MaxLink = 2 << 10

// Skip says whether a crawl leaves l unfetched whatever else links to it: external when it names
// another service; else skipped, with its kind as the rule, or with a rule of its path: session for a
// direct child of the session collection sessions, action for a path with an Actions segment, or
// outside. Both are empty for a link the crawl may fetch.
func Skip(l redfish.Link, sessions string) (action, rule string) {
	return skip(l, sessions, false)
}

// Seedable says whether path may be a seed: Skip would leave it fetchable, or skips it only for lying
// outside /redfish, and it is absolute.
func Seedable(path string) bool {
	action, _ := skip(redfish.Link{Raw: path}, "", true)
	return action == "" && strings.HasPrefix(path, "/")
}

func skip(l redfish.Link, sessions string, anywhere bool) (action, rule string) {
	ref := redfish.ParseRef(l.Raw)
	switch {
	case ref.External:
		return "external", ""
	case l.Kind != redfish.ToResource:
		return "skipped", string(l.Kind)
	}
	path, query, _ := strings.Cut(ref.Key, "?")
	segments := strings.Split(path, "/")
	switch {
	case sessionChild(segments, sessions):
		return "skipped", "session"
	case slices.ContainsFunc(segments, func(s string) bool { return unescaped(s) == "Actions" }):
		return "skipped", "action"
	case outside(l.Raw, path, query, segments, anywhere):
		return "skipped", "outside"
	}
	return "", ""
}

// SessionChild says whether path names a direct child of the session collection sessions, as Skip judges one: each
// segment compared decoded and without case, any query and trailing slashes aside.
func SessionChild(path, sessions string) bool {
	key, _, _ := strings.Cut(redfish.ParseRef(path).Key, "?")
	return sessionChild(strings.Split(key, "/"), sessions)
}

// sessionChild says whether a path of segments names a direct child of the collection sessions, each
// segment compared decoded and without case.
func sessionChild(segments []string, sessions string) bool {
	if sessions == "" {
		return false
	}
	coll := strings.Split(strings.TrimSuffix(sessions, "/"), "/")
	if len(segments) != len(coll)+1 {
		return false
	}
	child := segments[len(coll)]
	return child != "" && !isDot(child) && slices.EqualFunc(segments[:len(coll)], coll, func(a, b string) bool {
		return strings.EqualFold(unescaped(a), unescaped(b))
	})
}

func outside(raw, path, query string, segments []string, anywhere bool) bool {
	upper := strings.ToUpper(path)
	return !anywhere && path != "/redfish" && !strings.HasPrefix(path, "/redfish/") || len(raw) > MaxLink ||
		slices.ContainsFunc(segments[1:], func(s string) bool { return s == "" || isDot(s) }) ||
		strings.Contains(upper, "%2F") || strings.Contains(upper, "%5C") ||
		strings.ContainsFunc(path+query, func(c rune) bool { return c <= ' ' || c >= 0x7f || c == '\\' })
}

func isDot(segment string) bool {
	d := unescaped(segment)
	return d == "." || d == ".."
}

// unescaped is segment with its percent-encoding decoded, or as written when it does not decode.
func unescaped(segment string) string {
	if d, err := url.PathUnescape(segment); err == nil {
		return d
	}
	return segment
}
