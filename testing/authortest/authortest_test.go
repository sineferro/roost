// SPDX-License-Identifier: BSD-3-Clause

package authortest

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/machines"
)

// A machine the caller has changed in memory, whose file is as it was, is captured as changed.
func TestCaptureOfAMachineChangedInMemory(t *testing.T) {
	dir := Empty(t)
	m := *machines.Named(t, "plain")
	capture(t, dir, &m, "first", m.Machine.Family)
	held := *m.Machine
	held.Styles = maps.Clone(held.Styles)
	style := held.Styles["bmc"]
	style.Headers = append(slices.Clone(style.Headers), []string{"X-Held", "1"})
	held.Styles["bmc"], m.Machine = style, &held
	capture(t, dir, &m, "second", m.Machine.Family)
	for name, want := range map[string]bool{"first": false, "second": true} {
		data, err := os.ReadFile(filepath.Join(dir, roostdir.SanitizedDir, name, "requests.jsonl"))
		if err != nil || bytes.Contains(data, []byte("X-Held")) != want {
			t.Errorf("the capture %s shows the added header: %v (%v), want %v", name, !want, err, want)
		}
	}
}

// refusing is a test that notes that it failed, and ends the goroutine that it is run in as one does.
type refusing struct {
	testing.TB
	failed bool
}

func (r *refusing) Fatalf(string, ...any) {
	r.failed = true
	runtime.Goexit()
}

// A proposal that would write over what an author wrote is refused, unless it says that it replaces it.
func TestApplyOverWhatIsThere(t *testing.T) {
	for _, c := range []struct {
		f       Fragment
		refused bool
		want    string
	}{
		{Fragment{File: "f.yaml", Mode: "create", YAML: "a: 2"}, true, "a: 1\n"},
		{Fragment{File: "f.yaml", At: "/a", Mode: "at", YAML: "2"}, true, "a: 1\n"},
		{Fragment{File: "f.yaml", At: "/a", Mode: "replaces", YAML: "2"}, false, "a: 2\n"},
	} {
		dir := t.TempDir()
		at := filepath.Join(dir, "f.yaml")
		if err := os.WriteFile(at, []byte("a: 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r, done := &refusing{TB: t}, make(chan struct{})
		go func() {
			defer close(done)
			Apply(r, dir, []Fragment{c.f})
		}()
		<-done
		if data, err := os.ReadFile(at); err != nil || string(data) != c.want || r.failed != c.refused {
			t.Errorf("%s at %q: refused %v, the file %q (%v); want refused %v, %q", c.f.Mode, c.f.At, r.failed, data, err,
				c.refused, c.want)
		}
	}
}
