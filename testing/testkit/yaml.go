// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// YAMLRefusals are the words in which a file of a roost is refused before anything asks what it says.
var YAMLRefusals = []string{
	"is over the byte limit", "is not YAML", "holds more than one document", "takes the nodes over their limit",
	"has a mapping or sequence too wide", "is nested too deep", "has an anchor", "has an alias", "has a merge key",
	"has a tag outside the core schema", "has an unknown field", "has a value of the wrong type", "has an unknown version",
	"is of another kind", "has a key twice", "holds no document", "takes the wide mappings over their limit",
}

// YAMLRefused says whether why is a refusal in one of YAMLRefusals, whatever it says of the place.
func YAMLRefused(why string) bool {
	return slices.ContainsFunc(YAMLRefusals, func(is string) bool { return strings.HasPrefix(why, is) })
}

// Says is whether the refusal why is want: one of YAMLRefusals whatever it says of the place, or want on whatever line.
func Says(why, want string) bool {
	bare := slices.ContainsFunc(YAMLRefusals, func(is string) bool { return strings.HasSuffix(want, is) })
	return Unlined(why) == want || bare && (strings.HasPrefix(why, want) || strings.HasPrefix(Unlined(why), want))
}

// Pad is body, some YAML, grown by a comment to n bytes.
func Pad(body string, n int) string { return body + "#" + strings.Repeat("x", n-len(body)-2) + "\n" }

// Nodes is the nodes of a tree, as the reader of YAML counts them.
func Nodes(n *yaml.Node) int {
	c := 1
	for _, k := range n.Content {
		c += Nodes(k)
	}
	return c
}

// MachineOfNodes is a machine of n nodes, all but a few of them lists of ones in its root's body.
func MachineOfNodes(t testing.TB, n int) string {
	t.Helper()
	return ofNodes(t, n, "apiVersion: roost/v1\nkind: Machine\nfamily: plain\nstyles:\n  c:\n    encoding: compact\nresources:\n"+
		"  - path: /redfish/v1\n    style: c\n    body:\n", "      l${i}:\n", "        - 1\n")
}

// ScenarioOfNodes is a scenario of n nodes, all but a few of them in the lists of ones its requests have for bodies, none
// past what a body may encode.
func ScenarioOfNodes(t testing.TB, n int) string {
	t.Helper()
	return ofNodes(t, n, "apiVersion: roost/v1\nkind: Scenario\nsteps:\n  - session:\n      login: admin\n      requests:\n",
		"        - method: POST\n          path: /redfish/v1\n          body:\n", "            - 1\n")
}

// ofNodes is head grown to n nodes by items, each numbered where it says ${i} and followed by a list of ones. It is in block
// style, where each node follows a byte that introduces it, so that its structure counts as many nodes as it holds.
func ofNodes(t testing.TB, n int, head, item, one string) string {
	t.Helper()
	count := func(text string) int {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatal(err)
		}
		return Nodes(&doc)
	}
	own := count(head+item) - count(head) // the nodes of an item, whose list is a null while it is empty
	var b strings.Builder
	b.WriteString(head)
	for i, rest := 0, n-count(head); rest > 0; i++ {
		ones := min(4000, rest-own)
		if left := rest - own - ones; 0 < left && left < own {
			ones -= own
		}
		b.WriteString(strings.ReplaceAll(item, "${i}", strconv.Itoa(i)) + strings.Repeat(one, ones))
		rest -= own + ones
	}
	if got := count(b.String()); got != n {
		t.Fatalf("%d nodes made of %d", got, n)
	}
	return b.String()
}
