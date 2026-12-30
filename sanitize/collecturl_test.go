// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/internal/rules"
)

// Strong URL values count against the collected bytes as they are read, so past the bound they refuse the run; weak
// ones are only redacted where they stand, and count for nothing.
func TestURLValueBytes(t *testing.T) {
	const each = 128
	body := func(unit string) string {
		var b strings.Builder
		for i := range 4 {
			b.WriteString("http://rvcap.example/?k=" + strings.Repeat(unit, each/2)[1:] + string(rune('b'+i)) + " ")
		}
		return `{"Description": "` + b.String() + `"}`
	}
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	vocab := dmtf.Words()
	was := valueByteLimit
	valueByteLimit = 4 * each * 9 / 10
	defer func() { valueByteLimit = was }()
	for unit, want := range map[string]error{"a1": errTooMany, "aa": nil} {
		c := newCollector(baseSet(t, base), vocab)
		if _, err := c.scan(c.set, "", []byte(body(unit)), 0); err != nil {
			t.Fatal(err)
		}
		if err := c.addSecrets(); !errors.Is(err, want) || want == nil && len(c.secrets) != 0 {
			t.Errorf("four values of %q: error %v, %d taken as secrets; want %v", unit, err, len(c.secrets), want)
		}
	}
}
