// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/testing/testkit"
)

// Captures sanitized before the stamp are told in one line with their number, however many there are. One with the marker and
// one that does not read are told by name, one that is listed and not there by its place, and one with a stamp not at all.
func TestCaptureNotices(t *testing.T) {
	data, err := os.ReadFile("../capdir/testdata/format1/capture.json")
	testkit.Must(t, err)
	stamped := string(data)
	old, _, found := strings.Cut(stamped, ",\n \"sanitized\"")
	if old += "\n}\n"; !found {
		t.Fatal("the frozen capture.json has no stamp")
	}
	in := func(name string) string { return "captures/sanitized/" + name + "/capture.json" }
	files := map[string]string{in("new"): stamped, in("raw"): old,
		"captures/sanitized/raw/UNSANITIZED": "{}\n", in("odd"): "{}\n",
		"captures/sanitized/ipmi/sdr.txt": "\n"}
	each := []string{"captures/sanitized/odd: its capture.json does not read, so nothing says that it is sanitized",
		"captures/sanitized/raw carries the marker UNSANITIZED, so it is raw: sanitize it, and do not share it as it is"}
	for _, c := range []struct {
		add  string
		want []string
	}{
		{"", each},
		{"one", append(slices.Clone(each), unstamped("1"))},
		{"two", append(slices.Clone(each), unstamped("2"))},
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

// A name that no capture may have is not repeated: it may hold what the sanitizer would have replaced.
func TestCaptureNoticesOfAnOddName(t *testing.T) {
	const at = "captures/sanitized/rack 9 of HUNTER2/"
	for file, says := range map[string]string{
		"UNSANITIZED":  " carries the marker UNSANITIZED, so it is raw: sanitize it, and do not share it as it is",
		"capture.json": ": its capture.json does not read, so nothing says that it is sanitized",
	} {
		ch, err := check(made(t, map[string]string{at + file: "{}\n"}))
		if err != nil {
			t.Fatalf("Check = %v, want the roost taken", err)
		}
		want := []string{"a capture in captures/sanitized whose name is none" + says}
		if got := ch.Notices(); !slices.Equal(got, want) {
			t.Errorf("Notices = %q, want %q", got, want)
		}
	}
}

// A directory of more entries than a check looks through is told as not looked through, and one of as many as it does is.
func TestCaptureNoticesBound(t *testing.T) {
	dir := made(t, nil)
	at := filepath.Join(dir, "captures/sanitized")
	testkit.Must(t, os.MkdirAll(at, 0o700))
	for i := range 4096 {
		testkit.Must(t, os.Mkdir(filepath.Join(at, strconv.Itoa(i)), 0o700))
	}
	const cut = "captures/sanitized was not looked through for captures with no stamp of the sanitizer's"
	for _, want := range [][]string{nil, {cut}} {
		ch, err := check(dir)
		if err != nil {
			t.Fatalf("Check = %v, want the roost taken", err)
		}
		if got := ch.Notices(); !slices.Equal(got, want) {
			t.Errorf("Notices = %q, want %q", got, want)
		}
		testkit.Must(t, os.MkdirAll(filepath.Join(at, "more"), 0o700))
	}
}

func unstamped(n string) string {
	return "captures/sanitized: captures with no stamp of the sanitizer's: " + n + ". A build before the stamp sanitized them, " +
		"or they are raw and lost their marker. Unless you know that they were sanitized, sanitize them again from the raw " +
		"captures before you share them; roost capture verify tells which they are"
}
