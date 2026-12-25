// SPDX-License-Identifier: BSD-3-Clause

package trace_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sineferro/roost/internal/trace"
)

func TestPut(t *testing.T) {
	// Past what a streamed sidecar holds waiting for the disk, which a body in hand must not be held to.
	big := bytes.Repeat([]byte("0123456789abcdef"), 9<<20/16)
	t.Run("a body in hand is stored whole before Put returns", func(t *testing.T) {
		dir := newDir(t)
		w := create(t, dir)
		b, err := w.Put("bodies/1.resp", big)
		if err != nil {
			t.Fatal(err)
		}
		want := trace.Body{File: "bodies/1.resp", Len: int64(len(big)), SHA256: sum(big), Stored: int64(len(big))}
		if !reflect.DeepEqual(b, want) {
			t.Errorf("body %+v, want %+v", b, want)
		}
		got, err := os.ReadFile(filepath.Join(dir, b.File))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, big) {
			t.Errorf("the sidecar holds %d bytes, want the %d of the body", len(got), len(big))
		}
		if info, err := os.Stat(filepath.Join(dir, b.File)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the sidecar's mode: %v %v", info, err)
		}
	})
	t.Run("a body past the trace's cap is refused whole and leaves its share of the cap", func(t *testing.T) {
		dir := newDir(t)
		w, err := trace.Create(dir, header(), 100)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Put("bodies/1.resp", bytes.Repeat([]byte("x"), 101)); err == nil {
			t.Fatal("Put stored a body past the trace's cap")
		}
		if _, err := os.Stat(filepath.Join(dir, "bodies/1.resp")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a refused body left its sidecar: %v", err)
		}
		if b, err := w.Put("bodies/2.resp", bytes.Repeat([]byte("y"), 100)); err != nil || b.Stored != 100 {
			t.Errorf("a body at the cap after a refusal: %+v %v", b, err)
		}
	})
	t.Run("a name that is not a sidecar's, one taken, or a closed writer is refused", func(t *testing.T) {
		dir := newDir(t)
		w := create(t, dir)
		if _, err := w.Put("bodies/1.req", []byte("a")); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"../x", "trace.jsonl", "bodies/1.body", "bodies/1.req"} {
			if _, err := w.Put(name, []byte("b")); err == nil {
				t.Errorf("Put took %q", name)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Put("bodies/2.req", []byte("c")); err == nil {
			t.Error("Put wrote through a closed writer")
		}
	})
}

func TestGap(t *testing.T) {
	t.Run("gaps read back in the order written, between the lines around them", func(t *testing.T) {
		dir := newDir(t)
		w := create(t, dir)
		gaps := []trace.Gap{{Lost: 3, From: 1.5, To: 4.25}, {Lost: 1, From: 9, To: 9}}
		addAll(t, w, line(1))
		for _, g := range gaps {
			if err := w.Gap(g); err != nil {
				t.Fatalf("Gap(%+v): %v", g, err)
			}
		}
		addAll(t, w, line(6))
		tr := closeAndRead(t, w, dir)
		if !reflect.DeepEqual(tr.Gaps, gaps) || len(tr.Lines) != 2 {
			t.Errorf("read gaps %+v and %d lines, want %+v and 2", tr.Gaps, len(tr.Lines), gaps)
		}
	})
	t.Run("a gap that loses nothing, or ends before it starts, is refused", func(t *testing.T) {
		for _, g := range []trace.Gap{{Lost: 0, From: 1, To: 1}, {Lost: 2, From: 5, To: 4}} {
			dir := newDir(t)
			w := create(t, dir)
			if err := w.Gap(g); !errors.Is(err, trace.ErrMalformed) {
				t.Errorf("Gap(%+v): %v, want ErrMalformed", g, err)
			}
			if err := w.Gap(trace.Gap{Lost: 1, From: 1, To: 1}); err != nil {
				t.Errorf("a valid gap after the refused one: %v", err)
			}
		}
	})
}

// stopped writes lines 1..n and then stop, and returns the trace's path.
func stopped(t *testing.T, n int, stop trace.Stop) string {
	t.Helper()
	dir := newDir(t)
	w := create(t, dir)
	for seq := 1; seq <= n; seq++ {
		addAll(t, w, line(seq))
	}
	if err := w.Stop(stop); err != nil {
		t.Fatalf("Stop(%+v): %v", stop, err)
	}
	if err := w.Add(line(n + 1)); err == nil {
		t.Error("a line after the stop was taken")
	}
	if err := w.Stop(stop); err == nil {
		t.Error("a second stop was taken")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, trace.File)
}

func TestStop(t *testing.T) {
	t.Run("the stop is the last line and reads back with what it cut", func(t *testing.T) {
		for _, stop := range []trace.Stop{{T: 12.5, Cut: []int{}}, {T: 300.25, Cut: []int{3, 1}}} {
			tr := read(t, stopped(t, 3, stop))
			if tr.Stop == nil || !reflect.DeepEqual(*tr.Stop, stop) || len(tr.Lines) != 3 {
				t.Errorf("read stop %+v and %d lines, want %+v and 3", tr.Stop, len(tr.Lines), stop)
			}
		}
	})
	t.Run("a stop that cuts a seq it cannot name is refused", func(t *testing.T) {
		for _, cut := range [][]int{{0}, {2, 2}} {
			dir := newDir(t)
			w := create(t, dir)
			if err := w.Stop(trace.Stop{T: 1, Cut: cut}); !errors.Is(err, trace.ErrMalformed) {
				t.Errorf("Stop cutting %v: %v, want ErrMalformed", cut, err)
			}
			if err := w.Stop(trace.Stop{T: 1, Cut: []int{}}); err != nil {
				t.Errorf("a valid stop after the refused one: %v", err)
			}
		}
	})
}
