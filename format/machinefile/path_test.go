// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"fmt"
	"github.com/sineferro/roost/testing/testkit"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
)

func TestMachinePaths(t *testing.T) {
	const (
		bytes   = "a path with a space, a backslash or a byte outside printable ASCII"
		escaped = "a path with an escaped slash, backslash or dot"
		dots    = "a path with a dot segment"
		empty   = "a path with an empty segment"
	)
	// at is the one place each path is read, by its pointer.
	at := map[string]func(p string) string{
		"/resources/0/path": func(p string) string { return machine + "resources:\n  - {path: " + p + ", style: c, text: x}\n" },
		"/resources/1/collection/members/0": func(p string) string {
			return root + "  - {path: /redfish/v1/m, style: c, collection: {type: X, members: [" + p + "]}}\n"
		},
		"/failures/0/path": func(p string) string { return root + "failures: [{path: " + p + ", status: 404, form: e}]\n" },
		"/hostOff/edits/0/path": func(p string) string {
			return root + "hostOff: {dark: [c], status: 503, form: e, edits: [{path: " + p + ", pointer: /a, value: 1}]}\n"
		},
	}
	for _, c := range []struct {
		name, path, why string
	}{
		{"a plain path", `/redfish/v1/Systems/1`, ""},
		{"an escaped space", `/redfish/v1/a%20b`, ""},
		{"an escaped colon", `/redfish/v1/a%3Ab`, ""},
		{"a dot inside a name", `/redfish/v1/a.b`, ""},
		{"a backslash", `"/redfish/v1/a\\b"`, bytes},
		{"a space", `"/redfish/v1/a b"`, bytes},
		{"a non-ASCII letter", `"/redfish/v1/\u00e9"`, bytes},
		{"an escaped slash", `/redfish/v1/a%2fb`, escaped},
		{"an escaped slash in capitals", `/redfish/v1/a%2Fb`, escaped},
		{"an escaped backslash", `/redfish/v1/a%5cb`, escaped},
		{"an escaped dot", `/redfish/v1/a%2eb`, escaped},
		{"a dot segment", `/redfish/v1/./x`, dots},
		{"a dotdot segment", `/redfish/v1/../x`, dots},
		{"a broken escape", `/redfish/v1/%zz`, "a path with an escape that is none"},
		{"a trailing slash", `/redfish/v1/x/`, empty},
		{"an empty segment", `/redfish/v1//x`, empty},
		{"a dot segment behind an escape", `/redfish/v1/%2e/x`, dots},
		{"a query", `"/redfish/v1/x?y"`, "a path with a query or a fragment"},
		{"a fragment", `/redfish/v1/x#y`, "a path with a query or a fragment"},
		{"another root", `/redfishes/v1`, "a path outside /redfish"},
		{"a path over 2 KiB", "/redfish/" + strings.Repeat("a", 2048), "a path over 2 KiB"},
	} {
		for place, doc := range at {
			t.Run(place+" of "+c.name, func(t *testing.T) {
				_, err := machinefile.Read([]byte(doc(c.path)))
				want := "<nil>"
				if c.why != "" {
					want = "is not a valid machine: " + place + ": " + c.why
				}
				if !testkit.Says(fmt.Sprint(err), want) {
					t.Errorf("Read = %v, want %s", err, want)
				}
			})
		}
	}
}

// FuzzPathOK holds a machine's path to the rules of a scenario's, bar the slash at the end it never takes.
func FuzzPathOK(f *testing.F) {
	for _, p := range []string{"/redfish", "/redfish/", "/redfish/v1/Systems/1", "/redfish/v1/Systems/1/", "/redfish//",
		"/redfish/v1/./x", "/redfish/v1/%2e/x", "/redfish/v1/a%2Fb", "/redfish/v1/a%5cb", "/redfish/a\\b", "/redfish/v1/a%20b",
		"/redfish/v1/a b", "/redfish/v1/\u00e9", "/redfish/v1/x?y", "/redfish/v1/x#y", "/redfish/v1/%zz", "", "/"} {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if got, want := machinefile.PathOK(p), wantPath(p) && !strings.HasSuffix(p, "/"); got != want {
			t.Fatalf("PathOK(%q) = %v, want %v", p, got, want)
		}
	})
}

// wantPath is the rules of a scenario path read byte by byte.
func wantPath(p string) bool {
	if len(p) > 2048 {
		return false
	}
	for i := range len(p) {
		if c := p[i]; c <= ' ' || c >= 0x7f || c == '\\' || c == '?' || c == '#' {
			return false
		}
	}
	rest, ok := strings.CutPrefix(strings.TrimSuffix(p, "/"), "/redfish")
	if !ok || rest != "" && rest[0] != '/' {
		return false
	}
	if rest == "" {
		return true
	}
	for _, seg := range strings.Split(rest[1:], "/") {
		low := strings.ToLower(seg)
		if seg == "" || seg == "." || seg == ".." || strings.Contains(low, "%2f") || strings.Contains(low, "%5c") ||
			strings.Contains(low, "%2e") {
			return false
		}
		for i := range len(seg) {
			if seg[i] == '%' && (i+2 >= len(seg) || !isHex(seg[i+1]) || !isHex(seg[i+2])) {
				return false
			}
		}
	}
	return true
}

func isHex(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' }
