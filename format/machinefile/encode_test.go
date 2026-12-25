// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
)

func TestIndent(t *testing.T) {
	write := func(style string) string {
		m, err := machinefile.Read([]byte(strings.Replace(root, "c: {}", "c: "+style, 1)))
		if err != nil {
			t.Fatalf("Read = %v", err)
		}
		return string(machinefile.Encode(machinefile.Object{{Name: "a", Value: machinefile.Number("1")}}, m.Styles["c"]))
	}
	for _, c := range []struct{ name, style, want string }{
		{"two spaces where none is given", "{encoding: indented}", "{\n  \"a\": 1\n}"},
		{"as many as given", "{encoding: indented, indent: 4}", "{\n    \"a\": 1\n}"},
		{"one", "{encoding: indented, indent: 1}", "{\n \"a\": 1\n}"},
		{"eight", "{encoding: indented, indent: 8}", "{\n        \"a\": 1\n}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := write(c.style); got != c.want {
				t.Errorf("written %q, want %q", got, c.want)
			}
		})
	}
}
