// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/testing/testkit"
)

// Captures sanitized before the stamp are told in one line with their number, however many there are; one with a stamp, one
// with the marker and one that does not read are not among them.
func TestUnstampedNotice(t *testing.T) {
	data, err := os.ReadFile("../capdir/testdata/format1/capture.json")
	testkit.Must(t, err)
	stamped := string(data)
	old, _, found := strings.Cut(stamped, ",\n \"sanitized\"")
	if old += "\n}\n"; !found {
		t.Fatal("the frozen capture.json has no stamp")
	}
	in := func(name string) string { return "captures/sanitized/" + name + "/capture.json" }
	files := map[string]string{in("new"): stamped, in("raw"): old,
		"captures/sanitized/raw/UNSANITIZED": "{}\n", in("odd"): "{}\n"}
	for _, c := range []struct {
		add  string
		want []string
	}{
		{"", nil},
		{"one", []string{unstamped("1")}},
		{"two", []string{unstamped("2")}},
	} {
		if c.add != "" {
			files[in(c.add)] = old
		}
		ch, err := check(made(t, files))
		if err != nil {
			t.Fatalf("Check = %v, want the roost taken", err)
		}
		if got := ch.Notices(); !slices.Equal(got, c.want) {
			t.Errorf("with %q too, Notices = %q, want %q", c.add, got, c.want)
		}
	}
}

func unstamped(n string) string {
	return "captures/sanitized: captures with no stamp of the sanitizer's: " + n + ". A build before the stamp sanitized them, " +
		"or they are raw and lost their marker. Unless you know that they were sanitized, sanitize them again from the raw " +
		"captures before you share them; roost capture verify tells which they are"
}
