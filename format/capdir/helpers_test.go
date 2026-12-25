// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
)

var start = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

const rootBody = "{\"Big\": 1152921504606846977 }"

type sampleFetch struct {
	req  capdir.Request
	body []byte
	file string // where the body lands, by its Content-Type
}

func sampleFetches() []sampleFetch {
	get := func(seq int, url string, status int, headers ...[2]string) capdir.Request {
		return capdir.Request{
			Seq: seq, Phase: "crawl", Method: "GET", URL: url, From: "/redfish/v1", ReqHeaders: [][2]string{},
			Status: status, RespHeaders: headers, Reused: true,
		}
	}
	escaped := func(r capdir.Request, raw ...int) capdir.Request { r.RawHeaders = raw; return r }
	root := capdir.Request{Seq: 1, Phase: "crawl", Method: "GET", URL: "/redfish/v1",
		ReqHeaders: [][2]string{{"X-Auth-Token", "<redacted:32>"}}, Status: 200, Reason: "OK",
		RespHeaders: [][2]string{{"Content-Type", "application/json; charset=UTF-8"}, {"Allow", "GET"}, {"Allow", "HEAD"}},
		Timing:      capdir.Timing{DNS: 1, Connect: 3, TLS: 11, TTFB: 420, Total: 431}}
	return []sampleFetch{
		{root, []byte(rootBody), "bodies/1.json"},
		{
			escaped(get(2, "/redfish/v1/Fabrics/RELAY_0", 404, [2]string{"Server", "x"}, [2]string{"content-type", "text/html"},
				[2]string{"X-Raw", `caf\x80 \\`}, [2]string{"X-Path", `C:\temp`}), 2),
			[]byte("<html>404</html>"), "bodies/2.html",
		},
		{get(3, "/redfish/v1/Retired", 404), []byte{}, "bodies/3.bin"},
		{get(4, "/redfish/v1/$metadata", 200, [2]string{"Content-Type", "application/xml"}), []byte("<Edmx/>"), "bodies/4.xml"},
		{get(5, "/redfish/v1/Shelf", 404, [2]string{"Content-Type", "text/plain"}), []byte("Not Found"), "bodies/5.txt"},
		{
			get(6, "/redfish/v1/Problem", 400, [2]string{"Content-Type", "application/problem+json"}),
			[]byte("{}"), "bodies/6.json",
		},
		{ // 7 went unsent
			get(8, "/redfish/v1/Blob", 200, [2]string{"Content-Type", "application/octet-stream"}),
			[]byte{0, 1}, "bodies/8.bin",
		},
		{get(9, "/redfish/v1/Upper", 200, [2]string{"Content-Type", "Application/JSON"}), []byte("{}"), "bodies/9.json"},
		{
			get(10, "/redfish/v1/Spaced", 200, [2]string{"Content-Type", " text/plain ; charset=utf-8"}),
			[]byte("x"), "bodies/10.txt",
		},
		{get(11, "/redfish/v1/TextXML", 200, [2]string{"Content-Type", "text/xml"}), []byte("<a/>"), "bodies/11.xml"},
		{get(12, "/redfish/v1/Atom", 200, [2]string{"Content-Type", "application/atom+xml"}), []byte("<feed/>"), "bodies/12.xml"},
		{
			get(13, "/redfish/v1/TwoTypes", 200,
				[2]string{"Content-Type", "image/png"}, [2]string{"Content-Type", "application/json"}),
			[]byte("{}"), "bodies/13.bin",
		},
		{
			func() capdir.Request {
				r := get(14, "/redfish/v1/SessionService/Sessions", 201)
				r.Method, r.Reused, r.Resent = "POST", false, true
				return r
			}(),
			[]byte{}, "bodies/14.bin",
		},
		{
			func() capdir.Request {
				r := get(15, "/redfish/v1/Accented", 200)
				r.Reason, r.RawReason = `caf\xe9 \\`, true
				return r
			}(),
			[]byte{}, "bodies/15.bin",
		},
		{ // nil lists, written as []
			capdir.Request{
				Seq: 16, Phase: "probe", Method: "GET", URL: "/redfish/v1/Gone", From: "/redfish/v1", Error: "connection reset",
			},
			nil, "",
		},
	}
}

var sampleLinks = []capdir.Link{
	{
		From: "/redfish/v1", Pointer: "/Systems/@odata.id", Raw: "/redfish/v1/Systems/",
		Key: "/redfish/v1/Systems", Action: "alias",
	},
	{
		From: "/redfish/v1", Pointer: "/Links/0/@odata.id", Raw: "https://pdu.example/x",
		Key: "https://pdu.example/x", Action: "external",
	},
	{
		From: "/redfish/v1/UpdateService", Pointer: "/HttpPushUri", Raw: "/redfish/v1/UpdateService/upload",
		Key: "/redfish/v1/UpdateService/upload", Action: "skipped", Rule: "upload",
	},
}

// sampleProbes are one line of each outcome, the unsent one as a stop leaves it; the sent one is the
// sample's probe-phase request.
var sampleProbes = []capdir.Probe{
	{ID: "unknown-path", Target: "/redfish/v1/Gone", Outcome: "sent", Seq: new(16)},
	{ID: "sensors-expand-1", Target: "", Outcome: "not-applicable"},
	{ID: "root-if-none-match", Target: "", Outcome: "unsent"},
}

func startCapture() capdir.Capture {
	return capdir.Capture{Format: capdir.Format, Tool: "tyto capture 0.5.0", Start: start,
		Target: "bmc.example", PlatformID: "plat-x", Role: "bmc",
		HostState: capdir.HostState{Start: map[string]string{"/redfish/v1/Systems/1": "On"}},
		Logout:    "none",
		Sessions:  capdir.Sessions{Start: &capdir.SessionCount{Count: 2, Own: true}},
		Limits: capdir.Limits{IntervalMS: 250, TimeoutMS: 60000, BackoffBaseMS: 5000, BackoffCapMS: 300000, Retries: 3,
			ErrorRun: 5, MaxRequests: 50000, MaxRuntimeMS: 7200000, ReloginWindowMS: 60000, MaxBody: 64 << 20, LogPages: 2,
			LogEntries: 20, MaxMembers: new(200), MaxLinks: 500000, MaxLinkBytes: 256 << 20, LatencyFactor: 3,
			Pass2DelayMS: 60000, Pass2Changes: 10000, HealthFails: 3, MaxUnhealthyMS: 600000, ProbeTimeoutMS: 270000},
		Probes: capdir.Probes{Catalogue: 1, Enabled: true}, Pass2: "default"}
}

func endCapture() capdir.Capture {
	c := startCapture()
	c.End = start.Add(41 * time.Minute)
	c.HostState.End = map[string]string{
		"/redfish/v1/Systems/3": "Off", "/redfish/v1/Systems/1": "On",
		"/redfish/v1/Systems/4": "On", "/redfish/v1/Systems/2": "Off",
	}
	c.HostState.Changed = new(true)
	c.Sessions.End = &capdir.SessionCount{}
	c.Logout = "ok"
	c.TLS = capdir.TLSFacts{
		Version: "TLS 1.3", Cipher: "TLS_AES_128_GCM_SHA256", LeafSHA256: "ab", Subject: "CN=bmc", Issuer: "CN=ca",
	}
	c.Guards = capdir.Guards{Backoff: 3, Errors: 2}
	forty, none := 40, 0
	c.Caps = []capdir.Cap{
		{Collection: "/redfish/v1/Managers/1/LogServices/Log/Entries", Pages: 3, Entries: 20, Count: &forty},
		{Collection: "/redfish/v1/Systems/1/LogServices/SEL/Entries", Pages: 1, Entries: 2},
		{Collection: "/redfish/v1/Systems/1/LogServices/Event/Entries", Pages: 1, Entries: 0, Count: &none},
	}
	c.Stop = "complete"
	c.Skew = &capdir.Skew{MS: -9000, Seq: 1}
	return c
}

// newDir is an empty output directory, as atrest.Open makes one.
func newDir(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "capture")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// started is a writer just created on an empty directory.
func started(t testing.TB) (string, *capdir.Writer) {
	t.Helper()
	dir := newDir(t)
	w, err := capdir.Create(dir, marker.Capture, startCapture())
	if err != nil {
		t.Fatal(err)
	}
	return dir, w
}

// emptyAndUsable holds when dir was left empty and still takes a capture.
func emptyAndUsable(t *testing.T, dir string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("the directory holds %d entries (%v), want it left empty", len(entries), err)
	}
	if _, err := capdir.Create(dir, marker.Capture, startCapture()); err != nil {
		t.Fatalf("the directory left behind refuses a valid capture: %v", err)
	}
}

// add writes r and its body as a capture does: the body, when there is one, streamed to its file
// first, then the line naming it.
func add(w *capdir.Writer, r capdir.Request, body []byte) error {
	if body != nil {
		b, err := w.Body(r.Seq, r.RespHeaders, bytes.NewReader(body))
		if err != nil {
			return err
		}
		r.Body = b
	}
	return w.Add(r)
}

func fill(t testing.TB, w *capdir.Writer) {
	t.Helper()
	for _, f := range sampleFetches() {
		if err := add(w, f.req, f.body); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range sampleLinks {
		if err := w.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}
}

func writeSample(t testing.TB) string {
	t.Helper()
	dir, w := started(t)
	fill(t, w)
	if err := w.Close(endCapture()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func opened(t *testing.T, dir string) *capdir.Dir {
	t.Helper()
	d, err := capdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func asJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func filesUnder(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

// sampleHostState and sampleSessions are the sample's objects as written.
const (
	sampleHostState = `"hostState":{"start":{"/redfish/v1/Systems/1":"On"},` +
		`"end":{"/redfish/v1/Systems/1":"On","/redfish/v1/Systems/2":"Off",` +
		`"/redfish/v1/Systems/3":"Off","/redfish/v1/Systems/4":"On"},"changed":true}`
	sampleSessions = `"sessions":{"start":{"count":2,"own":true},"end":{"count":0,"own":false}}`
)
