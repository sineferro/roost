// SPDX-License-Identifier: BSD-3-Clause

package crawl_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/crawl"
)

// skipRules are the rules Skip can give.
var skipRules = []string{"action", "sse", "upload", "attachment", "image", "uri", "session", "outside"}

// decoded is a path segment with its percent-encoding decoded, or as written when it does not decode.
func decoded(segment string) string {
	if d, err := url.PathUnescape(segment); err == nil {
		return d
	}
	return segment
}

// childOf says whether path is a direct child of the collection coll, a segment that is not a dot one,
// both compared segment by segment, decoded and without case.
func childOf(path, coll string) bool {
	parent, child, ok := cutLast(path)
	if !ok || child == "" || decoded(child) == "." || decoded(child) == ".." {
		return false
	}
	want := strings.Split(strings.TrimSuffix(coll, "/"), "/")
	got := strings.Split(parent, "/")
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !strings.EqualFold(decoded(got[i]), decoded(want[i])) {
			return false
		}
	}
	return true
}

func cutLast(path string) (string, string, bool) {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "", "", false
	}
	return path[:i], path[i+1:], true
}

func FuzzSkip(f *testing.F) {
	const coll = "/redfish/v1/SessionService/Sessions"
	for _, raw := range []string{
		"https://pdu.example/redfish/v1/Actions/x", "//pdu.example/x", "/redfish/v1/Chassis/1", "/redfish", "/redfish/",
		"/redfish/v1/Systems/1/Actions/Reset", "/redfish/v1/Systems/1/%41ctions/Reset", "/redfish/v1/Systems/1/%61ctions/x",
		"/notredfish/Actions/x", "/redfish/v1/x?next=/Actions/x", "/redfish/v1/x?p=/../x", "/redfish/v1/../x",
		"/redfish/v1/%2E%2e/x", "/redfish/v1/x/..", "/redfish/v1/...", "/redfish/v1/a b", "/redfish/v1/a\\b",
		"/redfish/v1/x?q=a b", "/redfish/v1/x#/a b", "/redfish/v1/caf\u00e9", coll, coll + "/", coll + "/1", coll + "/1/",
		coll + "/7?$select=Id", coll + "/%37", coll + "/1/Oem", coll + "/Actions", coll + "/..", coll + "/%2e", coll + "/...",
		"/redfish/v1/SessionService/SessionsX/1", coll + "/1#/Oem", "", "#", "?", "%", "/redfish/v1/%zz",
		"/redfish/v1//x", "/redfish/v1/a%2fb", "/redfish/v1/a%5Cb", "/redfish/v1/x?a=%2F", coll + "/a%2Fb", coll + "//a",
		"/redfish/v1/sessionservice/%53essions/1", "/redfish/v1/" + strings.Repeat("x", 2037),
	} {
		f.Add(raw, uint8(0), uint8(0))
	}
	f.Add("/FWUpdate", uint8(3), uint8(0))
	f.Add(coll+"/1", uint8(2), uint8(1))
	f.Add("/redfish/v1/AccountService/Logins/1", uint8(0), uint8(2))
	f.Add("/redfish/v1/AccountService/Logins/1", uint8(0), uint8(3))
	keyRules := append([]string{""}, skipRules[:6]...)
	collections := []string{coll, coll + "/", "/redfish/v1/AccountService/Logins", "/redfish/v1/AccountService/Logins/"}
	f.Fuzz(func(t *testing.T, raw string, keyRule, collection uint8) {
		l := redfish.Link{Pointer: "/x", Raw: raw, Kind: redfish.Kind(keyRules[int(keyRule)%len(keyRules)])}
		sessions := collections[int(collection)%len(collections)]
		action, rule := crawl.Skip(l, sessions)
		if again, againRule := crawl.Skip(l, sessions); again != action || againRule != rule {
			t.Fatalf("Skip(%q) = %q, %q, then %q, %q", raw, action, rule, again, againRule)
		}
		ref := redfish.ParseRef(raw)
		switch {
		case ref.External:
			if action != "external" || rule != "" {
				t.Fatalf("Skip(%q) = %q, %q; an external link is external, never skipped by a rule", raw, action, rule)
			}
			return
		case action == "external" || action == "skipped" != slices.Contains(skipRules, rule) ||
			action != "" && action != "skipped":
			t.Fatalf("Skip(%q) = %q, %q; want skipped with one of the rules, or neither", raw, action, rule)
		case string(l.Kind) != "" && (action != "skipped" || rule != string(l.Kind)):
			t.Fatalf("Skip(%q) with key rule %s = %q, %q; a key rule comes first", raw, string(l.Kind), action, rule)
		}
		beforeFragment, _, _ := strings.Cut(raw, "#")
		path, _, _ := strings.Cut(beforeFragment, "?")
		for _, segment := range strings.Split(path, "/") {
			switch d := decoded(segment); {
			case d == "Actions" && action == "":
				t.Fatalf("Skip(%q) leaves a path with an Actions segment to the crawl", raw)
			case (d == "." || d == "..") && action == "":
				t.Fatalf("Skip(%q) leaves a path with a dot segment to the crawl", raw)
			}
		}
		keyPath, _, _ := strings.Cut(ref.Key, "?")
		upper := strings.ToUpper(keyPath)
		switch {
		case action == "" && strings.Contains(keyPath[min(1, len(keyPath)):], "//"):
			t.Fatalf("Skip(%q) leaves a path with an empty segment to the crawl", raw)
		case action == "" && (strings.Contains(upper, "%2F") || strings.Contains(upper, "%5C")):
			t.Fatalf("Skip(%q) leaves a path with an encoded separator to the crawl", raw)
		case action == "" && len(raw) > 2048:
			t.Fatalf("Skip(%q) leaves a link of %d bytes to the crawl", raw, len(raw))
		}
		if string(l.Kind) == "" && (rule == "session") != childOf(keyPath, sessions) {
			t.Fatalf("Skip(%q) gives rule %q, but whether %q is a direct child of %s is %v", raw, rule, keyPath, sessions,
				childOf(keyPath, sessions))
		}
	})
}
