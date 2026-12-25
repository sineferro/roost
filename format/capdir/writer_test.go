// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/testing/testkit"
)

func TestAdd(t *testing.T) {
	readBack := func(t *testing.T, dir string, w *capdir.Writer) *capdir.Dir {
		t.Helper()
		if err := w.Close(endCapture()); err != nil {
			t.Fatal(err)
		}
		return opened(t, dir)
	}
	t.Run("no body file when there is no body", func(t *testing.T) {
		dir, w := started(t)
		if err := add(w, capdir.Request{Seq: 1, Phase: "crawl"}, nil); err != nil {
			t.Fatal(err)
		}
		if d := readBack(t, dir, w); d.Requests[0].Body != nil || len(entryNames(t, filepath.Join(dir, "bodies"))) != 0 {
			t.Fatalf("body %+v, want none and no file", d.Requests[0].Body)
		}
	})
	t.Run("refuses a body record Body did not write for the request, writing nothing", func(t *testing.T) {
		dir, w := started(t)
		before := filesUnder(t, dir)
		forged := capdir.Request{Seq: 1, Phase: "crawl", Body: &capdir.Body{File: "capture.json", Len: 2}}
		if err := w.Add(forged); err == nil {
			t.Fatal("Add took a body record Body never wrote")
		}
		for _, edit := range []func(r *capdir.Request){
			func(r *capdir.Request) { r.Seq = 3 },
			func(r *capdir.Request) { r.Body.Len = 3 },
			func(r *capdir.Request) { r.Body.SHA256 = sha([]byte("[]")) },
			func(r *capdir.Request) { r.Body.File = "bodies/2.json" },
		} {
			b, err := w.Body(2, nil, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			r := capdir.Request{Seq: 2, Phase: "crawl", Body: b}
			edit(&r)
			if err := w.Add(r); err == nil {
				t.Fatalf("Add took %+v for the body %+v written for request 2", r, b)
			}
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("the refused Adds left %v, want %v", after, before)
		}
	})
	t.Run("a body record carries the coding the body was decoded from, and no other", func(t *testing.T) {
		dir, w := started(t)
		b, err := w.Body(1, nil, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		b.Coding = "gzip"
		if err := w.Add(capdir.Request{Seq: 1, Phase: "crawl", Body: b}); err != nil {
			t.Fatal(err)
		}
		if got := readBack(t, dir, w).Requests[0].Body; got == nil || *got != *b {
			t.Fatalf("read back %+v, want %+v", got, b)
		}
		_, w = started(t)
		if b, err = w.Body(1, nil, strings.NewReader("{}")); err != nil {
			t.Fatal(err)
		}
		b.Coding = "br"
		if err := w.Add(capdir.Request{Seq: 1, Phase: "crawl", Body: b}); err == nil {
			t.Fatal("Add took a body decoded from br, which the tool never decodes")
		}
	})
	t.Run("a refused line removes the body file Body wrote for it", func(t *testing.T) {
		dir, w := started(t)
		before := filesUnder(t, dir)
		b, err := w.Body(1, [][2]string{{"Content-Type", "application/json"}}, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Add(capdir.Request{Seq: 1, Phase: "pass3", Body: b}); err == nil {
			t.Fatal("Add = nil, want a refusal")
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("a refused Add left %v, want %v", after, before)
		}
	})
	t.Run("a line that cannot be appended whole leaves the file as it was and no body", func(t *testing.T) {
		if !alone(t) {
			return
		}
		dir, w := started(t)
		if err := add(w, capdir.Request{Seq: 1, Phase: "crawl"}, []byte("x")); err != nil {
			t.Fatal(err)
		}
		before := filesUnder(t, dir)
		info, err := os.Stat(filepath.Join(dir, "requests.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := w.Body(2, nil, strings.NewReader("y"))
		if err != nil {
			t.Fatal(err)
		}
		for _, room := range []uint64{0, 10} { // nothing of the line fits, then its first ten bytes alone
			restore := fileLimit(t, uint64(info.Size())+room)
			err = w.Add(capdir.Request{Seq: 2, Phase: "crawl", URL: strings.Repeat("u", 100), Body: b})
			restore()
			if err == nil {
				t.Fatalf("with room for %d bytes: Add = nil, want an error", room)
			}
			if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
				t.Fatalf("with room for %d bytes: a failed Add left %v, want %v", room, after, before)
			}
			if b, err = w.Body(2, nil, strings.NewReader("y")); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Add(capdir.Request{Seq: 2, Phase: "crawl", Body: b}); err != nil {
			t.Fatalf("the line after the failures: %v", err)
		}
		if d := readBack(t, dir, w); len(d.Requests) != 2 {
			t.Fatalf("%d requests read back, want 2", len(d.Requests))
		}
	})
	t.Run("sequence numbers that rise, with gaps", func(t *testing.T) {
		dir, w := started(t)
		for _, seq := range []int{1, 2, 5} {
			if err := add(w, capdir.Request{Seq: seq, Phase: "crawl"}, []byte("x")); err != nil {
				t.Fatalf("seq %d: %v", seq, err)
			}
		}
		if d := readBack(t, dir, w); len(d.Requests) != 3 {
			t.Fatalf("%d requests, want 3", len(d.Requests))
		}
	})
	t.Run("takes every phase the format lists", func(t *testing.T) {
		dir, w := started(t)
		phases := []capdir.Phase{"session", "host", "crawl", "probe", "health", "pass2"}
		for i, phase := range phases {
			if err := add(w, capdir.Request{Seq: i + 1, Phase: phase}, nil); err != nil {
				t.Fatalf("phase %s: %v", phase, err)
			}
		}
		d := readBack(t, dir, w)
		for i, phase := range phases {
			if i >= len(d.Requests) || d.Requests[i].Phase != phase {
				t.Fatalf("requests read back %+v, want one in each phase %v", d.Requests, phases)
			}
		}
	})
	crawl := func(r capdir.Request) capdir.Request { r.Phase = "crawl"; return r }
	for name, c := range map[string]struct {
		req           capdir.Request
		mention, leak string
	}{
		"a sequence number again": {crawl(capdir.Request{Seq: 2}), "", ""},
		"a header value that is not UTF-8": {
			crawl(capdir.Request{Seq: 3, RespHeaders: [][2]string{{"Server", "caf\xe9"}}}), "header", "Server",
		},
		"a reason that is not UTF-8": {crawl(capdir.Request{Seq: 3, Reason: "caf\xe9"}), "reason", "caf"},
		"a phase outside the format": {capdir.Request{Seq: 3, Phase: "pass3"}, "phase", "pass3"},
	} {
		t.Run("refuses "+name+", writing nothing", func(t *testing.T) {
			dir, w := started(t)
			if err := add(w, capdir.Request{Seq: 2, Phase: "crawl"}, []byte("x")); err != nil {
				t.Fatal(err)
			}
			before := filesUnder(t, dir)
			err := add(w, c.req, []byte("y"))
			if err == nil || !strings.Contains(err.Error(), c.mention) {
				t.Fatalf("Add = %v, want a refusal naming %q", err, c.mention)
			}
			if c.leak != "" && strings.Contains(err.Error(), c.leak) {
				t.Fatalf("Add = %v, an error that quotes %q", err, c.leak)
			}
			if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
				t.Fatalf("a refused Add changed the directory: %v, then %v", before, after)
			}
		})
	}
	t.Run("leaves no file open", func(t *testing.T) {
		writeSample(t)
		before := testkit.OpenFiles(t)
		dir := writeSample(t)
		d, err := capdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Body(d.Requests[0]); err != nil {
			t.Fatal(err)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(dir, "links.jsonl")); err != nil {
			t.Fatal(err)
		}
		if _, err := capdir.Open(dir); err == nil {
			t.Fatal("Open = nil, want an error")
		}
		for fd, target := range testkit.OpenFiles(t) {
			if before[fd] != target {
				t.Errorf("%s is open after writing and reading a capture, on descriptor %s", target, fd)
			}
		}
	})
}

// alone runs t again in a child process and reports whether this is that child, which goes on with
// the test. A test that caps file sizes needs one: the go command's test log, written by the same
// process, would fail under the cap.
func alone(t *testing.T) bool {
	t.Helper()
	const child = "CAPDIR_TEST_ALONE"
	if os.Getenv(child) == t.Name() {
		return true
	}
	var run []string
	for _, level := range strings.Split(t.Name(), "/") {
		run = append(run, "^"+regexp.QuoteMeta(level)+"$")
	}
	cmd := exec.Command(os.Args[0], "-test.run="+strings.Join(run, "/"), "-test.v")
	cmd.Env = append(os.Environ(), child+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
		t.Fatalf("%s in a child process: %v\n%s", t.Name(), err, out)
	}
	return false
}

// setCur sets a resource limit's field, which is unsigned on some systems and signed on others.
func setCur[T int64 | uint64](to *T, n uint64) { *to = T(n) }

// fileLimit caps the size of every file the process writes at n bytes, until the returned function
// puts the old cap back.
func fileLimit(t *testing.T, n uint64) (restore func()) {
	t.Helper()
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	small := limit
	setCur(&small.Cur, n)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &small); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
	}
}

// failingReader yields its bytes, then err.
type failingReader struct {
	data []byte
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if len(f.data) == 0 {
		return 0, f.err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestBody(t *testing.T) {
	t.Run("streams the body to its file, a byte at a time, hashing it on the way", func(t *testing.T) {
		dir, w := started(t)
		data := bytes.Repeat([]byte("{\"a\": 1}\n"), 1000)
		b, err := w.Body(7, [][2]string{{"Content-Type", "application/json"}}, iotest.OneByteReader(bytes.NewReader(data)))
		want := &capdir.Body{File: "bodies/7.json", Len: len(data), SHA256: sha(data)}
		if err != nil || !reflect.DeepEqual(b, want) {
			t.Fatalf("Body = %+v, %v; want %+v", b, err, want)
		}
		if got, err := os.ReadFile(filepath.Join(dir, "bodies", "7.json")); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("the file holds %d bytes (%v), want the %d streamed", len(got), err, len(data))
		}
	})
	t.Run("refuses a sequence number not above the last, writing nothing", func(t *testing.T) {
		dir, w := started(t)
		if err := add(w, capdir.Request{Seq: 2, Phase: "crawl"}, nil); err != nil {
			t.Fatal(err)
		}
		before := filesUnder(t, dir)
		for _, seq := range []int{1, 2} {
			if b, err := w.Body(seq, nil, strings.NewReader("x")); err == nil {
				t.Fatalf("Body(%d) = %+v after request 2, want a refusal", seq, b)
			}
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("a refused Body left %v, want %v", after, before)
		}
	})
	t.Run("a body that cannot be read to its end leaves no file", func(t *testing.T) {
		dir, w := started(t)
		before := filesUnder(t, dir)
		boom := errors.New("connection reset")
		if b, err := w.Body(1, nil, &failingReader{[]byte("half"), boom}); !errors.Is(err, boom) {
			t.Fatalf("Body = %+v, %v; want the read error", b, err)
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("a failed Body left %v, want %v", after, before)
		}
	})
	t.Run("a body that cannot be written whole leaves no file", func(t *testing.T) {
		if !alone(t) {
			return
		}
		dir, w := started(t)
		before := filesUnder(t, dir)
		restore := fileLimit(t, 10)
		b, err := w.Body(1, nil, strings.NewReader(strings.Repeat("b", 100)))
		restore()
		if err == nil {
			t.Fatalf("Body = %+v, want an error", b)
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("a failed Body left %v, want %v", after, before)
		}
	})
	t.Run("refuses to overwrite a body file", func(t *testing.T) {
		dir, w := started(t)
		planted := filepath.Join(dir, "bodies", "1.json")
		if err := os.WriteFile(planted, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := w.Body(1, [][2]string{{"Content-Type", "application/json"}}, strings.NewReader("{}"))
		if data, _ := os.ReadFile(planted); err == nil || string(data) != "keep" {
			t.Fatalf("Body = %v, file %q; want a refusal and the file kept", err, data)
		}
	})
}

// linkRules are the rules a skipped link can carry.
var linkRules = []capdir.Rule{"action", "sse", "upload", "attachment", "image", "uri", "session", "outside"}

func TestAddLink(t *testing.T) {
	t.Run("takes every action, and every rule on a skipped link", func(t *testing.T) {
		dir, w := started(t)
		var want []capdir.Link
		for _, action := range []capdir.Action{"fetched", "alias", "fragment", "external", "capped", "unfetched"} {
			want = append(want, capdir.Link{From: "/redfish/v1", Pointer: "/x", Raw: "/r", Key: "/r", Action: action})
		}
		for _, rule := range linkRules {
			want = append(want, capdir.Link{From: "/redfish/v1", Pointer: "/x", Raw: "/r", Key: "/r", Action: "skipped",
				Rule: rule})
		}
		for _, l := range want {
			if err := w.AddLink(l); err != nil {
				t.Fatalf("AddLink(%+v) = %v", l, err)
			}
		}
		if err := w.Close(endCapture()); err != nil {
			t.Fatal(err)
		}
		if got := opened(t, dir).Links; !reflect.DeepEqual(got, want) {
			t.Fatalf("links read back %+v, want %+v", got, want)
		}
	})
	dir, w := started(t)
	if err := w.AddLink(sampleLinks[0]); err != nil {
		t.Fatal(err)
	}
	skipped := sampleLinks[2]
	for name, l := range map[string]capdir.Link{
		"an unknown action":   {Action: "followed"},
		"a rule on a fetched": {Action: "fetched", Rule: "upload"},
	} {
		t.Run("refuses "+name+", writing nothing", func(t *testing.T) {
			l.From, l.Pointer, l.Raw, l.Key = skipped.From, skipped.Pointer, skipped.Raw, skipped.Key
			before := filesUnder(t, dir)
			if err := w.AddLink(l); err == nil {
				t.Error("AddLink = nil, want a refusal")
			}
			if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
				t.Fatalf("a refused AddLink changed the directory: %v, then %v", before, after)
			}
		})
	}
}

// writeProbed is the sample with a probes.jsonl line of each outcome.
func writeProbed(t testing.TB) string {
	t.Helper()
	dir, w := started(t)
	fill(t, w)
	for _, p := range sampleProbes {
		if err := w.AddProbe(p); err != nil {
			t.Fatalf("AddProbe(%+v) = %v", p, err)
		}
	}
	if err := w.Close(endCapture()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAddProbe(t *testing.T) {
	t.Run("an empty probes.jsonl from the start", func(t *testing.T) {
		dir := newDir(t)
		if _, err := capdir.Create(dir, marker.Capture, startCapture()); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(filepath.Join(dir, "probes.jsonl")); err != nil || len(data) != 0 {
			t.Fatalf("probes.jsonl after Create = %q (%v), want it empty", data, err)
		}
	})
	t.Run("each line as given, in order, 0600, and read back", func(t *testing.T) {
		old := syscall.Umask(0)
		defer syscall.Umask(old)
		dir := writeProbed(t)
		want := []string{
			`{"id":"unknown-path","target":"/redfish/v1/Gone","outcome":"sent","seq":16}`,
			`{"id":"sensors-expand-1","target":"","outcome":"not-applicable"}`,
			`{"id":"root-if-none-match","target":"","outcome":"unsent"}`,
		}
		if got := lines(t, filepath.Join(dir, "probes.jsonl")); !reflect.DeepEqual(got, want) {
			t.Errorf("probes.jsonl =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if info, err := os.Stat(filepath.Join(dir, "probes.jsonl")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("probes.jsonl: %v (%v), want mode 0600", info, err)
		}
		if got, want := asJSON(t, opened(t, dir).Probes), asJSON(t, sampleProbes); got != want {
			t.Errorf("probes read back %s, want %s", got, want)
		}
	})
	dir, w := started(t)
	if err := w.AddProbe(sampleProbes[0]); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]capdir.Probe{
		"an unknown outcome":           {ID: "x", Target: "/t", Outcome: "skipped"},
		"a sent probe without its seq": {ID: "x", Target: "/t", Outcome: "sent"},
		"an id that is not UTF-8":      {ID: "x\xff", Target: "/t", Outcome: "sent", Seq: new(3)},
	} {
		t.Run("refuses "+name+", writing nothing", func(t *testing.T) {
			before := filesUnder(t, dir)
			if err := w.AddProbe(p); err == nil {
				t.Error("AddProbe = nil, want a refusal")
			}
			if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
				t.Fatalf("a refused AddProbe changed the directory: %v, then %v", before, after)
			}
		})
	}
}

func TestProbeErrorsQuoteNoTarget(t *testing.T) {
	const target = "/redfish/v1/BmcSays/hello"
	_, w := started(t)
	err := w.AddProbe(capdir.Probe{ID: "x", Target: target, Outcome: "not-applicable"})
	if err == nil || strings.Contains(err.Error(), "BmcSays") {
		t.Errorf("AddProbe = %v, want a refusal that does not quote the target", err)
	}
	dir := writeProbed(t)
	if err := spoilFile(dir, "probes.jsonl", `"target":"","outcome":"not-applicable"`,
		`"target":"`+target+`","outcome":"not-applicable"`); err != nil {
		t.Fatal(err)
	}
	if _, err := capdir.Open(dir); err == nil || strings.Contains(err.Error(), "BmcSays") {
		t.Errorf("Open = %v, want a refusal that does not quote the target", err)
	}
}

func TestClose(t *testing.T) {
	long := startCapture()
	long.Note = strings.Repeat("a note longer than the final capture's ", 20)
	t.Run("replaces capture.json whole", func(t *testing.T) {
		dir := newDir(t)
		w, err := capdir.Create(dir, marker.Capture, long)
		if err != nil {
			t.Fatal(err)
		}
		reader, err := os.Open(filepath.Join(dir, "capture.json"))
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if err := w.Close(startCapture()); err != nil {
			t.Fatal(err)
		}
		if old, err := io.ReadAll(reader); err != nil || strings.TrimSpace(string(old)) != asJSON(t, long) {
			t.Errorf("a reader that opened capture.json before Close read %q (%v), want the old capture whole", old, err)
		}
		if data, err := os.ReadFile(filepath.Join(dir, "capture.json")); err != nil ||
			strings.TrimSpace(string(data)) != asJSON(t, startCapture()) {
			t.Errorf("capture.json after Close = %q (%v), want the final capture alone", data, err)
		}
		wantNames := []string{marker.Name, "bodies", "capture.json", "links.jsonl", "probes.jsonl", "requests.jsonl",
			"volatile.json"}
		if got := entryNames(t, dir); !reflect.DeepEqual(got, wantNames) {
			t.Errorf("directory holds %v", got)
		}
	})
	t.Run("refuses an end not in UTC, writing nothing", func(t *testing.T) {
		dir, w := started(t)
		before := filesUnder(t, dir)
		end := endCapture()
		end.End = end.End.In(time.FixedZone("", 0))
		if err := w.Close(end); err == nil {
			t.Fatal("Close = nil, want a refusal")
		}
		if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
			t.Fatalf("a refused Close changed the directory: %v, then %v", before, after)
		}
	})
	t.Run("leaves out a host state and session snapshots not read", func(t *testing.T) {
		dir, w := started(t)
		end := endCapture()
		end.HostState, end.Sessions = capdir.HostState{Start: map[string]string{}}, capdir.Sessions{}
		if err := w.Close(end); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "capture.json"))
		if err != nil || !strings.Contains(string(data), `"hostState":{"start":{}},`) ||
			!strings.Contains(string(data), `"sessions":{},`) {
			t.Errorf("capture.json = %q (%v), want an empty start map and nothing more of either", data, err)
		}
	})
	t.Run("a cap of zeros is taken", func(t *testing.T) {
		zero := 0
		end := endCapture()
		end.Caps = append(end.Caps, capdir.Cap{Collection: "/x", Count: &zero})
		_, w := started(t)
		if err := w.Close(end); err != nil {
			t.Errorf("Close(a cap of zeros) = %v, want it taken", err)
		}
	})
	t.Run("leaves no new file when the rename fails", func(t *testing.T) {
		dir := newDir(t)
		w, err := capdir.Create(dir, marker.Capture, long)
		if err != nil {
			t.Fatal(err)
		}
		capture := filepath.Join(dir, "capture.json")
		if err := os.Remove(capture); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(capture, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(startCapture()); err == nil {
			t.Fatal("Close = nil, want an error")
		}
		wantNames := []string{marker.Name, "bodies", "capture.json", "links.jsonl", "probes.jsonl", "requests.jsonl",
			"volatile.json"}
		if got := entryNames(t, dir); !reflect.DeepEqual(got, wantNames) {
			t.Fatalf("directory holds %v", got)
		}
	})
	t.Run("keeps the old capture.json when it cannot replace it", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes into any directory")
		}
		dir := newDir(t)
		w, err := capdir.Create(dir, marker.Capture, long)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)
		if err := w.Close(startCapture()); err == nil {
			t.Fatal("Close = nil, want an error")
		}
		if data, err := os.ReadFile(filepath.Join(dir, "capture.json")); err != nil ||
			strings.TrimSpace(string(data)) != asJSON(t, long) {
			t.Fatalf("capture.json = %q (%v), want the old capture", data, err)
		}
	})
}

// A writer whose bodies are bounded takes bodies up to the bound in total and refuses the next past it, leaving no
// file of it; a resumed directory counts the bodies its earlier runs wrote.
func TestBodiesBound(t *testing.T) {
	body := func(w *capdir.Writer, seq, n int) error {
		r := capdir.Request{Seq: seq, Phase: "crawl", Method: "GET", URL: "/redfish/v1", Status: 200, Reason: "OK",
			ReqHeaders: [][2]string{}, RespHeaders: [][2]string{{"Content-Type", "application/json"}}}
		b, err := w.Body(seq, r.RespHeaders, strings.NewReader(strings.Repeat("x", n)))
		if err != nil {
			return err
		}
		r.Body = b
		return w.Add(r)
	}
	dir, w := started(t)
	w.LimitBodies(10)
	if err := body(w, 1, 6); err != nil {
		t.Fatal(err)
	}
	if err := body(w, 2, 4); err != nil {
		t.Errorf("bodies at the bound: %v", err)
	}
	if err := body(w, 3, 1); !errors.Is(err, capdir.ErrBodies) {
		t.Errorf("a body past the bound: %v, want ErrBodies", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bodies", "3.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused body left its file: %v", err)
	}
	re, err := capdir.Check(dir, 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	re.LimitBodies(11)
	if err := body(re.Writer, 3, 2); !errors.Is(err, capdir.ErrBodies) {
		t.Errorf("a resumed directory's body past the bound with its earlier ones: %v, want ErrBodies", err)
	}
	if err := body(re.Writer, 3, 1); err != nil {
		t.Errorf("a resumed directory's body at the bound: %v", err)
	}
}
