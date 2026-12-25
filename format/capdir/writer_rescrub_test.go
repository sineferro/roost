// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/sineferro/roost/format/capdir"
)

// A body read again replaces the one Body wrote, its record with it, and leaves no other file; past the bound, or
// failing, it leaves no body at all. A resume takes the file a kill left part way through as a stray of the next
// request, and no other.
func TestRescrub(t *testing.T) {
	head := [][2]string{{"Content-Type", "application/json"}}
	line := func(seq int, b *capdir.Body) capdir.Request {
		return capdir.Request{Seq: seq, Phase: "crawl", Method: "GET", URL: "/redfish/v1", Status: 200, Reason: "OK",
			ReqHeaders: [][2]string{}, RespHeaders: head, Body: b}
	}
	doubled := func(r io.Reader) io.Reader {
		data, err := io.ReadAll(r)
		if err != nil {
			return iotest.ErrReader(err)
		}
		return bytes.NewReader(bytes.ReplaceAll(data, []byte("x"), []byte("yy")))
	}
	exists := func(dir, name string) bool {
		_, err := os.Stat(filepath.Join(dir, "bodies", name))
		return err == nil
	}
	t.Run("in place, its record with it", func(t *testing.T) {
		dir, w := started(t)
		first, err := w.Body(1, head, strings.NewReader("axb"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := w.Rescrub(1, doubled)
		data, _ := os.ReadFile(filepath.Join(dir, "bodies", "1.json"))
		if err != nil || string(data) != "ayyb" || b.Len != 4 || b.SHA256 == first.SHA256 || exists(dir, ".1.json.tmp") {
			t.Fatalf("read again: %+v (%v), the file %q", b, err, data)
		}
		if err := w.Add(line(1, first)); err == nil {
			t.Error("the line took the body's first record")
		}
	})
	t.Run("its record on the line", func(t *testing.T) {
		_, w := started(t)
		if _, err := w.Body(1, head, strings.NewReader("axb")); err != nil {
			t.Fatal(err)
		}
		b, err := w.Rescrub(1, doubled)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Add(line(1, b)); err != nil {
			t.Errorf("the line refused the body read again: %v", err)
		}
	})
	t.Run("only the body Body last wrote", func(t *testing.T) {
		dir, w := started(t)
		if _, err := w.Body(1, head, strings.NewReader("axb")); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Rescrub(2, doubled); err == nil || !exists(dir, "1.json") {
			t.Errorf("another request's body read again: %v", err)
		}
	})
	t.Run("past the bound or failing, none", func(t *testing.T) {
		for name, again := range map[string]func(io.Reader) io.Reader{
			"past the bound": doubled,
			"failing":        func(io.Reader) io.Reader { return iotest.ErrReader(errors.New("cut")) },
		} {
			dir, w := started(t)
			w.LimitBodies(3)
			if _, err := w.Body(1, head, strings.NewReader("axb")); err != nil {
				t.Fatal(err)
			}
			b, err := w.Rescrub(1, again)
			if err == nil || name == "past the bound" && !errors.Is(err, capdir.ErrBodies) || b != nil ||
				exists(dir, "1.json") || exists(dir, ".1.json.tmp") {
				t.Errorf("%s: %+v (%v), want an error and no file", name, b, err)
			}
		}
	})
	t.Run("a resume takes what a kill left of the next as strays, and nothing else", func(t *testing.T) {
		for _, c := range []struct {
			name string
			ok   bool
		}{{".2.json.tmp", true}, {".3.json.tmp", false}, {".2.json", false}} {
			dir, w := started(t)
			b, err := w.Body(1, head, strings.NewReader("axb"))
			if err != nil || w.Add(line(1, b)) != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"2.json", c.name} {
				if err := os.WriteFile(filepath.Join(dir, "bodies", name), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			re, err := capdir.Check(dir, 10, 1<<20)
			if (err == nil) != c.ok {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
			if c.ok && (re.Repair() != nil || exists(dir, "2.json") || exists(dir, c.name)) {
				t.Errorf("%s: the strays are not removed", c.name)
			}
		}
	})
}
