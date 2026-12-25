// SPDX-License-Identifier: BSD-3-Clause

package marker_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/program/version"
)

var allTools = map[string]marker.Tool{
	"capture": marker.Capture, "record": marker.Record, "fixtures": marker.Fixtures, "sanitize": marker.Sanitize,
}

// line is a marker line as a writer would leave it, but for the tool text.
func line(tool string) []byte {
	return fmt.Appendf(nil, "{\"unsanitized\":1,\"tool\":%q,\"format\":1,\"created\":\"2026-12-01T09:00:00Z\"}\n", tool)
}

func markerLine(t *testing.T, dir string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, marker.Name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOf(t *testing.T) {
	for name, tool := range allTools {
		t.Run("a marker "+name+" wrote gives that tool and this version", func(t *testing.T) {
			dir := t.TempDir()
			if err := marker.Create(dir, tool, 1, created); err != nil {
				t.Fatal(err)
			}
			data := markerLine(t, dir)
			got, ver, err := marker.Of(data)
			if err != nil || got != tool || ver != version.Code() {
				t.Errorf("Of = %v, %q, %v; want %v, %q", got, ver, err, tool, version.Code())
			}
		})
	}
	for name, data := range map[string][]byte{
		"a longer tool name":       line("roost sanitizer v1"),
		"no program":               line("sanitize v1"),
		"two spaces":               line("roost  sanitize v1"),
		"no version":               line("roost sanitize"),
		"an empty version":         line("roost sanitize "),
		"a version with a space":   line("roost sanitize v1 v2"),
		"a version with a newline": line("roost record \n"),
		"another tool":             line("other capture v1"),
		"no tool text":             line(""),
		"no tool member":           []byte(`{"unsanitized":1,"format":1,"created":"x"}` + "\n"),
		"a tool that is no string": []byte(`{"unsanitized":1,"tool":7,"format":1,"created":"x"}` + "\n"),
		"an unknown member":        []byte(`{"unsanitized":1,"tool":"roost capture v1","extra":1}` + "\n"),
		"a repeated tool member":   []byte(`{"tool":"roost capture v1","tool":"roost capture v1"}` + "\n"),
		"trailing bytes":           append(line("roost capture v1"), '{', '}'),
		"not JSON":                 []byte("roost sanitize v1\n"),
		"nothing":                  nil,
		"a line over the bound":    line("roost capture " + strings.Repeat("v", marker.MaxLine)),
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			if tool, ver, err := marker.Of(data); err == nil || tool != (marker.Tool{}) || ver != "" {
				t.Errorf("Of = %v, %q, %v; want no tool and an error", tool, ver, err)
			}
		})
	}
	t.Run("a line at the bound is read", func(t *testing.T) {
		data := line("roost capture v1")
		pad := marker.MaxLine - len(data)
		data = bytes.Replace(data, []byte(`"format":1`), []byte(`"format":1`+strings.Repeat(" ", pad)), 1)
		if len(data) != marker.MaxLine {
			t.Fatalf("test line is %d bytes", len(data))
		}
		if tool, _, err := marker.Of(data); err != nil || tool != marker.Capture {
			t.Errorf("Of = %v, %v; want capture", tool, err)
		}
	})
}

func TestMade(t *testing.T) {
	for name, tool := range allTools {
		for otherName, other := range allTools {
			dir := t.TempDir()
			if err := marker.Create(dir, other, 1, created); err != nil {
				t.Fatal(err)
			}
			if got := tool.Made(markerLine(t, dir)); got != (name == otherName) {
				t.Errorf("%s.Made(a %s marker) = %v", name, otherName, got)
			}
		}
	}
	zero := marker.Tool{}
	if marker.Sanitize.Made(line("roost sanitizer v1")) || marker.Sanitize.Made(nil) || zero.Made(line("roost sanitize v1")) {
		t.Error("Made accepted a line that names no tool, or the zero tool")
	}
}

func TestParse(t *testing.T) {
	if tool, ver, err := marker.Parse(marker.Capture.Name()); err != nil || tool != marker.Capture || ver != version.Code() {
		t.Errorf("Parse = %v, %q, %v", tool, ver, err)
	}
	if _, _, err := marker.Parse("roost capture"); err == nil {
		t.Error("Parse took a text with no version")
	}
	// The names that a tyto from before roost was a program of its own wrote are of the same tools.
	for name, tool := range allTools {
		if got, ver, err := marker.Parse("tyto " + name + " v0.5.1-3f5cbab"); err != nil || got != tool ||
			ver != "v0.5.1-3f5cbab" {
			t.Errorf("Parse of tyto's %s = %v, %q, %v", name, got, ver, err)
		}
	}
}

func TestOurs(t *testing.T) {
	const between = "20261224175202-0180ad6dc314"
	for _, text := range []string{
		"roost capture v0.1.0", "roost record unknown", "roost sanitize v0.1.0+dirty", "roost fixtures v0.2.0-rc.1",
		"roost capture v0.2.0-beta.12+dirty", "roost capture v0.0.0-" + between, "roost capture v0.1.1-0." + between + "+dirty",
		"roost capture v0.2.0-rc.1.0." + between,
		// What a published tyto wrote: a stamped build, one of a changed work tree, one with no tag, and go install's.
		"tyto capture v0.5.1-3f5cbab", "tyto record v0.5.1-3f5cbab-dirty", "tyto sanitize 3f5cbab", "tyto capture 3f5cbab-dirty",
		"tyto capture v0.5.1", "tyto capture unknown",
		// What tyto wrote between, with roost in it.
		"tyto capture roost/v0.1.0", "tyto record roost/v0.1.1-0." + between, "tyto sanitize roost/unknown",
	} {
		if !marker.Ours(text) {
			t.Errorf("%q is not taken for a tool's text", text)
		}
	}
	for _, text := range []string{
		"", "roost capture", "roost capture ", "roost serve v0.1.0", "other capture v0.1.0", " roost capture v0.1.0",
		"roost capture v0.1.0 ", "roost capture v0.1.0\n", "roost capture (devel)", "roost capture v0.1", "roost capture v01.0.0",
		"roost capture v1.2.70123456789", // a serial number for a patch
		"roost capture v0.0.0-10.20.30.40", "roost capture v1.2.3+bmc-rack12.example.net",
		"roost capture v0.0.0-aa-bb-cc-dd-ee-ff",
		"roost capture v0.0.0-aabbccddeeff", "roost capture v0.0.0-20261399175202-0180ad6dc314", "roost capture v0.1.0-rack12",
		"roost capture v0.1.0-rc1", "roost capture v0.1.0-rc.1-" + between, "roost capture v0.1.0-dirty",
		"roost capture v0.5.1-3f5cbab", "roost capture 3f5cbab", // a stamp, which roost never writes there
		"tyto capture v0.5.1-3f5cbabc", "tyto capture 3f5cbab-rack12", "tyto capture SN12345", "tyto capture roost/3f5cbab",
	} {
		if marker.Ours(text) {
			t.Errorf("%q is taken for a tool's text", text)
		}
	}
}

func FuzzOf(f *testing.F) {
	for _, tool := range allTools {
		f.Add(line(tool.Name()))
	}
	f.Add(line("tyto sanitize v1"))
	f.Add(line("roost  sanitize v1"))
	f.Add(line("tyto sanitize"))
	f.Add([]byte("{}\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tool, ver, err := marker.Of(data)
		if err != nil {
			if tool != (marker.Tool{}) || ver != "" {
				t.Fatalf("Of = %v, %q with %v", tool, ver, err)
			}
			return
		}
		if len(data) > marker.MaxLine || ver == "" || strings.ContainsAny(ver, " \n") || !tool.Made(data) {
			t.Fatalf("Of accepted %q as %v, %q", data, tool, ver)
		}
	})
}
