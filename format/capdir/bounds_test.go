// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/libhootl/testing/await"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/testing/testkit"
)

// A capture directory is bounded by what the capture tool writes under the limits its capture.json records: its
// lines by the request limit, past which a run writes only its session DELETEs, under a ceiling of 1M; what its lines
// hold once decoded by a sixteenth of the total.
func TestCaptureBounds(t *testing.T) {
	runs := func(n int) []capdir.Run { return make([]capdir.Run, n) }
	for _, c := range []struct {
		name  string
		limit int
		runs  []capdir.Run
		lines int
	}{
		{"the default request limit, one run", 50000, nil, 50003},
		{"a request limit of three runs", 50000, runs(3), 50015},
		{"no request limit recorded", 0, nil, 1 << 20},
		{"a request limit past the ceiling", 5 << 20, nil, 1 << 20},
		{"a request limit just under the ceiling", 1<<20 - 3, nil, 1 << 20},
		{"a request limit that would pass the ceiling with its DELETEs", 1<<20 - 2, nil, 1 << 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := capdir.CaptureBounds(capdir.Capture{Limits: capdir.Limits{MaxRequests: c.limit}, Runs: c.runs}, 7<<30)
			want := capdir.Bounds{Bytes: 7 << 30, Lines: c.lines, Headers: 4096, Header: 256 << 10, AllHeaders: 1 << 22,
				ListHeaders: 1 << 21, Volatile: 16 << 20, Held: 7 << 26, Links: 1 << 21}
			if b != want {
				t.Errorf("%+v, want %+v", b, want)
			}
		})
	}
	for _, c := range []struct {
		name                 string
		recorded, ceiling, n int64
	}{
		{"none recorded", 0, capdir.DefaultBody, capdir.DefaultBody},
		{"one recorded below the ceiling", 16, capdir.DefaultBody, 16},
		{"one recorded past the ceiling", capdir.MaxBody, capdir.DefaultBody, capdir.DefaultBody},
		{"one recorded under a raised ceiling", capdir.MaxBody, capdir.MaxBody, capdir.MaxBody},
	} {
		t.Run("a body limit, "+c.name, func(t *testing.T) {
			got := capdir.BodyLimit(capdir.Capture{Limits: capdir.Limits{MaxBody: c.recorded}}, c.ceiling)
			if got != c.n {
				t.Errorf("%d, want %d", got, c.n)
			}
		})
	}
}

// listed writes a capture directory recording a request limit of limit, of lines lines each with req request and
// resp response headers.
func listed(t *testing.T, limit, lines, req, resp int) string {
	t.Helper()
	dir := newDir(t)
	c := startCapture()
	c.Limits.MaxRequests = limit
	w, err := capdir.Create(dir, marker.Capture, c)
	if err != nil {
		t.Fatal(err)
	}
	fill := func(n int) [][2]string {
		hs := make([][2]string, n)
		for i := range hs {
			hs[i] = [2]string{"X-A", "b"}
		}
		return hs
	}
	for i := range lines {
		r := capdir.Request{Seq: i + 1, Phase: "crawl", Method: "GET", URL: fmt.Sprintf("/redfish/v1/X%d", i),
			Status: 404, Reason: "Not Found", ReqHeaders: fill(req), RespHeaders: fill(resp)}
		if err := w.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	end := endCapture()
	end.Limits.MaxRequests = limit
	if err := w.Close(end); err != nil {
		t.Fatal(err)
	}
	return dir
}

// OpenCapture reads a directory under the bounds its capture.json gives.
func TestOpenCapture(t *testing.T) {
	if d, err := capdir.OpenCapture(listed(t, 2, 5, 1, 1), capdir.DefaultTotal); err != nil {
		t.Errorf("a request limit of 2 and its 3 DELETEs: %v", err)
	} else {
		d.Close()
	}
	if _, err := capdir.OpenCapture(listed(t, 2, 6, 1, 1), capdir.DefaultTotal); !errors.Is(err, capdir.ErrLimit) {
		t.Errorf("a line past them: %v, want ErrLimit", err)
	}
	if _, err := capdir.OpenCapture(listed(t, 2, 1, 1, 1), 100); !errors.Is(err, capdir.ErrLimit) {
		t.Errorf("a total under the files': %v, want ErrLimit", err)
	}
}

// The request headers of every line are bounded together, and the response headers apart: the two are not summed.
func TestListHeaders(t *testing.T) {
	under := capdir.Bounds{Bytes: 1 << 30, ListHeaders: 20}
	if err := openUnder(t, listed(t, 0, 4, 5, 5), under); err != nil {
		t.Errorf("20 request and 20 response headers under 20 a list: %v", err)
	}
	for name, dir := range map[string]string{"request": listed(t, 0, 3, 7, 0), "response": listed(t, 0, 3, 0, 7)} {
		if err := openUnder(t, dir, under); !errors.Is(err, capdir.ErrLimit) {
			t.Errorf("21 %s headers under 20: %v, want ErrLimit", name, err)
		}
	}
}

// ReadCapture reads capture.json as an open does, and ReadMarkerIn the marker, each through the root given.
func TestReadThroughRoot(t *testing.T) {
	dir := listed(t, 9, 1, 0, 0)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if c, err := capdir.ReadCapture(root); err != nil || c.Limits.MaxRequests != 9 {
		t.Errorf("capture.json: request limit %d, %v; want 9", c.Limits.MaxRequests, err)
	}
	if line, err := capdir.ReadMarkerIn(root); err != nil || len(line) == 0 {
		t.Errorf("the marker: %q, %v", line, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "capture.json"), []byte(`{"format":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, marker.Name)); err != nil {
		t.Fatal(err)
	}
	if _, err := capdir.ReadCapture(root); err == nil {
		t.Error("a capture.json short of its fields was read")
	}
	if _, err := capdir.ReadMarkerIn(root); err == nil {
		t.Error("a missing marker was read")
	}
}

// padded is a crawl line of seq whose URL holds n bytes past the service root's.
func padded(seq, n int) capdir.Request {
	return capdir.Request{Seq: seq, Phase: "crawl", Method: "GET", URL: "/redfish/v1/" + strings.Repeat("x", n),
		ReqHeaders: [][2]string{}}
}

func TestRequestsBound(t *testing.T) {
	t.Run("the writer fills requests.jsonl to MaxLines bytes and refuses a line past them", func(t *testing.T) {
		dir, w := started(t)
		p := filepath.Join(dir, "requests.jsonl")
		size := func() int64 {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			return info.Size()
		}
		const pad = capdir.MaxLine - 1024
		seq, over := 0, int64(0) // over is a line's bytes besides its pad, as the last one written took
		for size()+pad+over+16 <= capdir.MaxLines {
			seq++
			before := size()
			if err := w.Add(padded(seq, pad)); err != nil {
				t.Fatalf("line %d: %v", seq, err)
			}
			over = size() - before - pad
		}
		seq++
		if err := w.Add(padded(seq, int(capdir.MaxLines-size()-over))); err != nil || size() != capdir.MaxLines {
			t.Fatalf("the line that fills it: %v, requests.jsonl %d bytes; want taken, %d", err, size(), capdir.MaxLines)
		}
		if err := w.Add(padded(seq+1, 0)); err == nil || size() != capdir.MaxLines {
			t.Errorf("a line past %d bytes: %v, requests.jsonl %d bytes; want refused, nothing written", capdir.MaxLines,
				err, size())
		}
	})
}

func TestCheckBodies(t *testing.T) {
	t.Run("Check hashes a body as it reads it, never holding it whole", func(t *testing.T) {
		dir, w := started(t)
		const size = 32 << 20
		headers := [][2]string{{"Content-Type", "application/octet-stream"}}
		body, err := w.Body(1, headers, bytes.NewReader(make([]byte, size)))
		if err != nil {
			t.Fatal(err)
		}
		line := capdir.Request{Seq: 1, Phase: "crawl", Method: "GET", URL: "/redfish/v1/", ReqHeaders: [][2]string{},
			Status: 200, Reason: "OK", RespHeaders: headers, Body: body}
		if err := w.Add(line); err != nil {
			t.Fatal(err)
		}
		var before, grownTo runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err = capdir.Check(dir, 2, size)
		runtime.ReadMemStats(&grownTo)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if grown := grownTo.TotalAlloc - before.TotalAlloc; grown > 8<<20 {
			t.Errorf("checking a body of 32 MiB took %d MiB", grown>>20)
		}
	})
}

// What a resumed run writes again is judged by no line of it, only to be there and a file of its own.
func TestCheckRewritten(t *testing.T) {
	for _, name := range []string{"links.jsonl", "probes.jsonl"} {
		for _, c := range []struct {
			name  string
			spoil func(path string) error
			taken bool
		}{
			{"torn", func(path string) error { return os.WriteFile(path, []byte(`{"id":"unk`), 0o600) }, true},
			{"gone", os.Remove, false},
			{"a link", func(path string) error {
				return errors.Join(os.Rename(path, path+".old"), os.Symlink(path+".old", path))
			}, false},
		} {
			t.Run(name+" "+c.name, func(t *testing.T) {
				dir, _ := started(t)
				if err := c.spoil(filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
				re, err := capdir.Check(dir, 2, 1<<20)
				if (err == nil) != c.taken {
					t.Fatalf("Check = %v, want it taken: %v", err, c.taken)
				}
				if err != nil {
					return
				}
				if err := re.Rewrite(); err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(data) != 0 {
					t.Errorf("%s after Rewrite = %q, %v; want it empty", name, data, err)
				}
			})
		}
	}
}

// What stands where the bodies should is refused by what it is, and not opened, which would wait on a FIFO for good.
func TestCheckBodiesNoDirectory(t *testing.T) {
	dir, _ := started(t)
	bodies := filepath.Join(dir, "bodies")
	testkit.Must(t, errors.Join(os.Remove(bodies), syscall.Mkfifo(bodies, 0o600)))
	done := make(chan error, 1)
	go func() {
		_, err := capdir.Check(dir, 2, 1<<20)
		done <- err
	}()
	if err := await.Within(t, done, "a FIFO to be refused"); !errors.Is(err, atrest.ErrNotRegular) {
		t.Errorf("Check = %v, want %v", err, atrest.ErrNotRegular)
	}
}

func TestCaptureStops(t *testing.T) {
	t.Run("capture.json takes a stop a run gives, max-log among them, and refuses any other", func(t *testing.T) {
		for stop, taken := range map[capdir.Stop]bool{"": true, "complete": true, "max-log": true, "write-error": true,
			"later": false} {
			c := startCapture()
			c.Stop = stop
			if _, err := capdir.Create(newDir(t), marker.Capture, c); (err == nil) != taken {
				t.Errorf("stop %q: %v, want taken %v", stop, err, taken)
			}
		}
	})
}

func TestLinksStreamBound(t *testing.T) {
	t.Run("a streamed links.jsonl line past MaxLine is refused as one, a line within it read", func(t *testing.T) {
		dir, w := started(t)
		link := capdir.Link{From: "/redfish/v1", Pointer: "/Systems", Raw: "/redfish/v1/Systems", Key: "/redfish/v1/Systems",
			Action: "unfetched"}
		if err := w.AddLink(link); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(startCapture()); err != nil {
			t.Fatal(err)
		}
		d, err := capdir.OpenCapture(dir, capdir.DefaultTotal)
		if err != nil {
			t.Fatal(err)
		}
		var got []capdir.Link
		if err := d.EachLink(func(l capdir.Link) error { got = append(got, l); return nil }); err != nil || len(got) != 1 ||
			got[0] != link {
			t.Errorf("read %+v, %v; want the one link", got, err)
		}
		d.Close()
		long := bytes.Repeat([]byte("x"), capdir.MaxLine+1)
		if err := os.WriteFile(filepath.Join(dir, "links.jsonl"), long, 0o600); err != nil {
			t.Fatal(err)
		}
		if d, err = capdir.OpenCapture(dir, capdir.DefaultTotal); err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if err := d.EachLink(func(capdir.Link) error { return nil }); !errors.Is(err, capdir.ErrLong) {
			t.Errorf("a line of MaxLine+1 bytes with no newline: %v, want ErrLong", err)
		}
	})
}

// openUnder opens dir through a root under b.
func openUnder(t *testing.T, dir string, b capdir.Bounds) error {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	d, err := capdir.OpenRoot(root, b)
	if err == nil {
		d.Close()
	}
	return err
}

// heldBy is what the lines of dir's requests.jsonl hold once decoded, as a read charges them.
func heldBy(t *testing.T, dir string) int64 {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	for line := range bytes.Lines(data) {
		var r capdir.Request
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		n += int64(len(line)) + capdir.LineCost + capdir.HeaderCost*int64(len(r.ReqHeaders)+len(r.RespHeaders))
	}
	return n
}

// The decoded lines of requests.jsonl are charged their bytes and a fixed cost a line and a header, so many small
// lines inside every count bound are refused before they hold far more memory than the file takes.
func TestHeldBound(t *testing.T) {
	dir := listed(t, 0, 40, 3, 5)
	held := heldBy(t, dir)
	if err := openUnder(t, dir, capdir.Bounds{Bytes: 1 << 30, Held: held}); err != nil {
		t.Errorf("lines holding exactly the bound: %v", err)
	}
	if err := openUnder(t, dir, capdir.Bounds{Bytes: 1 << 30, Held: held - 1}); !errors.Is(err, capdir.ErrLimit) {
		t.Errorf("lines holding one byte past the bound: %v, want ErrLimit", err)
	}
}

// broken is a directory of lines lines whose second line is not JSON.
func broken(t *testing.T, lines int) string {
	t.Helper()
	dir := listed(t, 0, lines, 0, 0)
	p := filepath.Join(dir, "requests.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.SplitAfter(string(data), "\n")
	all[1] = "{\n"
	if err := os.WriteFile(p, []byte(strings.Join(all, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// requests.jsonl's lines are counted before any is decoded, so a file past the line bound, or past what the held
// bound takes at a line's fixed cost, is refused without decoding the lines inside the bound.
func TestLinesCountedFirst(t *testing.T) {
	dir := broken(t, 4)
	for name, b := range map[string]capdir.Bounds{
		"lines":         {Bytes: 1 << 30, Lines: 3},
		"held per line": {Bytes: 1 << 30, Held: 4*capdir.LineCost - 1},
	} {
		t.Run("past the "+name+" bound", func(t *testing.T) {
			if err := openUnder(t, dir, b); !errors.Is(err, capdir.ErrLimit) {
				t.Errorf("%v, want ErrLimit before the broken line is read", err)
			}
		})
		b.Lines, b.Held = 0, 0
		t.Run("inside the "+name+" bound", func(t *testing.T) {
			if err := openUnder(t, dir, b); err == nil || errors.Is(err, capdir.ErrLimit) {
				t.Errorf("%v, want the broken line refused as malformed", err)
			}
		})
	}
}

// headered is a capture directory of one line holding a response header of n bytes, name and value.
func headered(t *testing.T, n int) string {
	t.Helper()
	dir, w := started(t)
	r := capdir.Request{Seq: 1, Phase: "crawl", Method: "GET", URL: "/redfish/v1", Status: 200, Reason: "OK",
		RespHeaders: [][2]string{{"X-A", strings.Repeat("b", n-3)}}}
	if err := w.Add(r); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(endCapture()); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A capture directory's header is bounded by the longest the capture tool writes: a wire line of 64 KiB, each byte
// escaped as four. The writer refuses a longer one, so what it writes reads back, and the reader refuses one a
// directory holds anyway.
func TestCaptureHeaderBound(t *testing.T) {
	dir := headered(t, 256<<10)
	if d, err := capdir.OpenCapture(dir, capdir.DefaultTotal); err != nil {
		t.Errorf("a header of 256 KiB: %v", err)
	} else {
		d.Close()
	}
	_, w := started(t)
	r := capdir.Request{Seq: 1, Phase: "crawl", Method: "GET", URL: "/redfish/v1", Status: 200, Reason: "OK",
		RespHeaders: [][2]string{{"X-A", strings.Repeat("b", 256<<10-3+1)}}}
	if err := w.Add(r); !errors.Is(err, capdir.ErrHeader) {
		t.Errorf("the writer given a header one byte past 256 KiB: %v, want ErrHeader", err)
	}
	p := filepath.Join(dir, "requests.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.Replace(data, []byte(`"X-A"`), []byte(`"X-AA"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := capdir.OpenCapture(dir, capdir.DefaultTotal); !errors.Is(err, capdir.ErrLimit) {
		t.Errorf("a directory holding a header one byte past 256 KiB: %v, want ErrLimit", err)
	}
}

// links.jsonl's lines are bounded by count as well as bytes, as each costs a decode however short.
func TestLinkLines(t *testing.T) {
	dir := writeSample(t)
	links := func(most int) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		d, err := capdir.OpenRoot(root, capdir.Bounds{Bytes: 1 << 30, Links: most})
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		return d.EachLink(func(capdir.Link) error { return nil })
	}
	if err := links(len(sampleLinks)); err != nil {
		t.Errorf("%d links under a bound of as many: %v", len(sampleLinks), err)
	}
	if err := links(len(sampleLinks) - 1); !errors.Is(err, capdir.ErrLimit) {
		t.Errorf("%d links under a bound of one fewer: %v, want ErrLimit", len(sampleLinks), err)
	}
}

// A bounded open takes no more lines, held bytes or links than its bounds, however requests.jsonl and links.jsonl
// read, and never fails past them for another reason than a bound or the format.
func FuzzOpenRoot(f *testing.F) {
	dir := writeSample(f)
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			f.Fatal(err)
		}
		return b
	}
	capture, requests, links := read("capture.json"), read("requests.jsonl"), read("links.jsonl")
	volatile := read("volatile.json")
	all := uint16(bytes.Count(requests, []byte("\n")))
	for _, n := range []uint16{0, 1, all - 1, all} {
		f.Add(capture, requests, links, n, int64(0))
		f.Add(capture, requests, links, n, int64(1<<20))
		f.Add(capture, requests, links, n, int64(4*capdir.LineCost-1))
		f.Add(capture, append(bytes.Repeat([]byte("\n"), 5), requests...), links, n, int64(1<<20))
	}
	f.Fuzz(func(t *testing.T, capture, requests, links []byte, lines uint16, held int64) {
		dir := placed(t, capture, requests, links, nil)
		if err := os.WriteFile(filepath.Join(dir, "volatile.json"), volatile, 0o600); err != nil {
			t.Fatal(err)
		}
		b := capdir.Bounds{Bytes: 1 << 30, Lines: int(lines), Held: max(held, 0), Links: int(lines)}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		d, err := capdir.OpenRoot(root, b)
		if err != nil {
			return
		}
		defer d.Close()
		if b.Lines > 0 && len(d.Requests) > b.Lines {
			t.Fatalf("%d lines under a bound of %d", len(d.Requests), b.Lines)
		}
		var charged int64
		for _, r := range d.Requests {
			charged += capdir.LineCost + capdir.HeaderCost*int64(len(r.ReqHeaders)+len(r.RespHeaders))
		}
		if b.Held > 0 && charged > b.Held {
			t.Fatalf("lines charged at least %d held under a bound of %d", charged, b.Held)
		}
		n := 0
		if err := d.EachLink(func(capdir.Link) error { n++; return nil }); err == nil && b.Links > 0 && n > b.Links {
			t.Fatalf("%d links under a bound of %d", n, b.Links)
		}
	})
}
