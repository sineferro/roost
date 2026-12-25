// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

// The writer writes no capture.json longer than a reader takes, whichever of its calls would.
func TestCaptureLineBounded(t *testing.T) {
	size := func(dir string) int {
		data, err := os.ReadFile(filepath.Join(dir, "capture.json"))
		if err != nil {
			t.Fatal(err)
		}
		return len(data)
	}
	dir, w := started(t)
	c := endCapture()
	if err := w.Close(c); err != nil {
		t.Fatal(err)
	}
	c.Note += strings.Repeat("n", capdir.MaxLine-size(dir))
	if err := w.Close(c); err != nil || size(dir) != capdir.MaxLine {
		t.Fatalf("a capture.json of MaxLine bytes: %v, %d bytes written", err, size(dir))
	}
	opened(t, dir)
	if err := capdir.SetTags(dir, nil, "u1", ""); !errors.Is(err, capdir.ErrUntaggable) || !errors.Is(err, capdir.ErrLong) {
		t.Errorf("a tag that makes it longer: %v, want ErrUntaggable, its line too long", err)
	}
	c.Note += "n"
	if err := w.Close(c); !errors.Is(err, capdir.ErrLong) {
		t.Errorf("one byte more: %v, want ErrLong", err)
	}
	if opened(t, dir); size(dir) != capdir.MaxLine {
		t.Errorf("a refused one left %d bytes", size(dir))
	}
}
