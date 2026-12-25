// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
)

func TestRoundTrip(t *testing.T) {
	d := opened(t, writeSample(t))
	if got, want := asJSON(t, d.Capture), asJSON(t, endCapture()); got != want {
		t.Errorf("capture.json =\n%s\nwant the final capture\n%s", got, want)
	}
	if !reflect.DeepEqual(d.Links, sampleLinks) {
		t.Errorf("links %+v, want %+v", d.Links, sampleLinks)
	}
	fetches := sampleFetches()
	if len(d.Requests) != len(fetches) {
		t.Fatalf("%d requests, want %d", len(d.Requests), len(fetches))
	}
	for i, f := range fetches {
		got, want := d.Requests[i], f.req
		if want.ReqHeaders == nil {
			want.ReqHeaders = [][2]string{}
		}
		if want.RespHeaders == nil {
			want.RespHeaders = [][2]string{}
		}
		if f.body != nil {
			want.Body = &capdir.Body{File: f.file, Len: len(f.body), SHA256: sha(f.body)}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("request %d = %+v, want %+v", f.req.Seq, got, want)
			continue
		}
		if f.body == nil {
			continue
		}
		if body, err := d.Body(got); err != nil || string(body) != string(f.body) {
			t.Errorf("request %d body %q, %v; want %q", f.req.Seq, body, err, f.body)
		}
	}
}

func TestModes(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	err := filepath.WalkDir(writeSample(t), func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if e.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", path, info.Mode().Perm(), want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreate(t *testing.T) {
	t.Run("the marker, then capture.json as it starts", func(t *testing.T) {
		dir := newDir(t)
		if _, err := capdir.Create(dir, marker.Record, startCapture()); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, marker.Name))
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Tool    string `json:"tool"`
			Format  int    `json:"format"`
			Created string `json:"created"`
		}
		if err := json.Unmarshal(data, &m); err != nil || m.Tool != marker.Record.Name() || m.Format != capdir.Format ||
			m.Created != start.Format(time.RFC3339) {
			t.Errorf("marker %q (%v), want tyto record, format %d, created at the start", data, err, capdir.Format)
		}
		data, err = os.ReadFile(filepath.Join(dir, "capture.json"))
		if err != nil || strings.TrimSpace(string(data)) != asJSON(t, startCapture()) || strings.Contains(string(data), "null") {
			t.Errorf("capture.json before Close = %q (%v), want the starting capture, with no null", data, err)
		}
	})
	t.Run("refuses a directory that does not exist, making none", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "absent")
		if _, err := capdir.Create(dir, marker.Capture, startCapture()); err == nil {
			t.Fatal("Create = nil, want a refusal")
		}
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("a refused Create made the directory (%v)", err)
		}
	})
	t.Run("refuses a directory that is not empty, leaving it as it was", func(t *testing.T) {
		dir := newDir(t)
		keep := filepath.Join(dir, "keep")
		if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := capdir.Create(dir, marker.Capture, startCapture()); err == nil {
			t.Fatal("Create = nil, want a refusal")
		}
		if names := entryNames(t, dir); !reflect.DeepEqual(names, []string{"keep"}) {
			t.Fatalf("a refused Create left %v, want keep alone", names)
		}
		if err := os.Remove(keep); err != nil {
			t.Fatal(err)
		}
		emptyAndUsable(t, dir)
	})
	t.Run("the format whatever the capture says", func(t *testing.T) {
		dir := newDir(t)
		c := startCapture()
		c.Format = 0
		w, err := capdir.Create(dir, marker.Capture, c)
		if err != nil {
			t.Fatal(err)
		}
		if d := opened(t, dir); d.Capture.Format != capdir.Format {
			t.Fatalf("format %d before Close, want %d", d.Capture.Format, capdir.Format)
		}
		c.Format = 2
		if err := w.Close(c); err != nil {
			t.Fatal(err)
		}
		if d := opened(t, dir); d.Capture.Format != capdir.Format {
			t.Fatalf("format %d, want %d", d.Capture.Format, capdir.Format)
		}
	})
	for name, c := range map[string]struct {
		tool    marker.Tool
		capture func() capdir.Capture
	}{
		"a tool left unset": {marker.Tool{}, startCapture},
		"a start not in UTC": {marker.Capture, func() capdir.Capture {
			c := startCapture()
			c.Start = c.Start.In(time.FixedZone("", 0))
			return c
		}},
		"a capture that is not UTF-8": {marker.Capture, func() capdir.Capture {
			c := startCapture()
			c.Note = "caf\xe9"
			return c
		}},
	} {
		t.Run("refuses "+name+", leaving the directory empty", func(t *testing.T) {
			dir := newDir(t)
			if _, err := capdir.Create(dir, c.tool, c.capture()); err == nil {
				t.Fatal("Create = nil, want a refusal")
			}
			emptyAndUsable(t, dir)
		})
	}
	t.Run("leaves the directory as given when the marker cannot be written", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes into any directory")
		}
		dir := newDir(t)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		if _, err := capdir.Create(dir, marker.Capture, startCapture()); err == nil {
			t.Fatal("Create = nil, want an error")
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		emptyAndUsable(t, dir)
	})
	t.Run("removes the marker when capture.json cannot be written", func(t *testing.T) {
		if !alone(t) {
			return
		}
		dir := newDir(t)
		c := startCapture()
		c.Note = strings.Repeat("n", 4096)
		restore := fileLimit(t, 1024) // the marker fits, capture.json does not
		_, err := capdir.Create(dir, marker.Capture, c)
		restore()
		if err == nil {
			t.Fatal("Create = nil, want an error")
		}
		emptyAndUsable(t, dir)
	})
}

func TestOnDisk(t *testing.T) {
	dir := writeSample(t)
	data, err := os.ReadFile(filepath.Join(dir, "capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	wantCapture := `{"format":1,"tool":"tyto capture 0.5.0","start":"2026-12-01T10:00:00Z","end":"2026-12-01T10:41:00Z",` +
		`"target":"bmc.example",` +
		`"platformId":"plat-x","role":"bmc","note":"","auth":"","family":"",` +
		`"tls":{"version":"TLS 1.3","cipher":"TLS_AES_128_GCM_SHA256","leafSha256":"ab","subject":"CN=bmc","issuer":"CN=ca"},` +
		sampleHostState + `,"logout":"ok",` + sampleSessions + `,` +
		`"limits":{"interval_ms":250,"timeout_ms":60000,"backoffBase_ms":5000,"backoffCap_ms":300000,"retries":3,` +
		`"errorRun":5,"maxRequests":50000,"maxRuntime_ms":7200000,"reloginWindow_ms":60000,"maxBody":67108864,"logPages":2,` +
		`"logEntries":20,"maxMembers":200,"maxLinks":500000,"maxLinkBytes":268435456,"latencyFactor":3,"pass2Delay_ms":60000,` +
		`"pass2Changes":10000,"healthFails":3,` +
		`"maxUnhealthy_ms":600000,"probeTimeout_ms":270000},"guards":{"backoff":3,"errors":2,"latency":0},` +
		`"caps":[{"collection":"/redfish/v1/Managers/1/LogServices/Log/Entries","pages":3,"entries":20,"count":40},` +
		`{"collection":"/redfish/v1/Systems/1/LogServices/SEL/Entries","pages":1,"entries":2},` +
		`{"collection":"/redfish/v1/Systems/1/LogServices/Event/Entries","pages":1,"entries":0,"count":0}],` +
		`"stop":"complete","exit":0,"probes":{"catalogue":1,"enabled":true},"pass2":"default",` +
		`"skew":{"ms":-9000,"seq":1}}`
	if got := strings.TrimSpace(string(data)); got != wantCapture {
		t.Errorf("capture.json =\n%s\nwant\n%s", got, wantCapture)
	}

	reqs := lines(t, filepath.Join(dir, "requests.jsonl"))
	if len(reqs) != len(sampleFetches()) {
		t.Fatalf("requests.jsonl has %d lines, want one per request, %d", len(reqs), len(sampleFetches()))
	}
	for i, want := range map[int]string{
		0: `{"seq":1,"phase":"crawl","method":"GET","url":"/redfish/v1","from":"",` +
			`"reqHeaders":[["X-Auth-Token","<redacted:32>"]],` +
			`"status":200,"reason":"OK",` +
			`"respHeaders":[["Content-Type","application/json; charset=UTF-8"],["Allow","GET"],["Allow","HEAD"]],` +
			`"body":{"file":"bodies/1.json","len":` + strconv.Itoa(len(rootBody)) +
			`,"sha256":"` + sha([]byte(rootBody)) + `"},` +
			`"timing_ms":{"dns":1,"connect":3,"tls":11,"ttfb":420,"total":431},"reused":false}`,
		len(reqs) - 3: `{"seq":14,"phase":"crawl","method":"POST","url":"/redfish/v1/SessionService/Sessions",` +
			`"from":"/redfish/v1","reqHeaders":[],"status":201,"reason":"","respHeaders":[],` +
			`"body":{"file":"bodies/14.bin","len":0,"sha256":"` + sha(nil) + `"},` +
			`"timing_ms":{"dns":0,"connect":0,"tls":0,"ttfb":0,"total":0},"reused":false,"resent":true}`,
		len(reqs) - 2: `{"seq":15,"phase":"crawl","method":"GET","url":"/redfish/v1/Accented","from":"/redfish/v1",` +
			`"reqHeaders":[],"status":200,"reason":"caf\\xe9 \\\\","rawReason":true,"respHeaders":[],` +
			`"body":{"file":"bodies/15.bin","len":0,"sha256":"` + sha(nil) + `"},` +
			`"timing_ms":{"dns":0,"connect":0,"tls":0,"ttfb":0,"total":0},"reused":true}`,
		len(reqs) - 1: `{"seq":16,"phase":"probe","method":"GET","url":"/redfish/v1/Gone","from":"/redfish/v1",` +
			`"reqHeaders":[],"status":0,"reason":"","respHeaders":[],` +
			`"timing_ms":{"dns":0,"connect":0,"tls":0,"ttfb":0,"total":0},"reused":false,"error":"connection reset"}`,
	} {
		if reqs[i] != want {
			t.Errorf("requests.jsonl line %d =\n%s\nwant\n%s", i+1, reqs[i], want)
		}
	}

	wantLinks := []string{
		`{"from":"/redfish/v1","pointer":"/Systems/@odata.id","raw":"/redfish/v1/Systems/",` +
			`"key":"/redfish/v1/Systems","action":"alias"}`,
		`{"from":"/redfish/v1","pointer":"/Links/0/@odata.id","raw":"https://pdu.example/x",` +
			`"key":"https://pdu.example/x","action":"external"}`,
		`{"from":"/redfish/v1/UpdateService","pointer":"/HttpPushUri","raw":"/redfish/v1/UpdateService/upload",` +
			`"key":"/redfish/v1/UpdateService/upload","action":"skipped","rule":"upload"}`,
	}
	if got := lines(t, filepath.Join(dir, "links.jsonl")); !reflect.DeepEqual(got, wantLinks) {
		t.Errorf("links.jsonl =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantLinks, "\n"))
	}
}

// openRefusals each spoil one line of the probed sample, one row per rule the reader holds; FuzzOpen is seeded
// from them. The decode is one strict path for every file, so its generic rules (an unknown, recased, repeated or
// missing key, a null, a value of another type) take one row each.
var openRefusals = []struct{ name, file, old, new string }{
	{"an unknown field", "capture.json", `"format":1`, `"format":1,"colour":"red"`},
	{"a capture key in another case", "capture.json", `"format":1`, `"FORMAT":1`},
	{"a capture key twice", "capture.json", `"format":1`, `"format":2,"format":1`},
	{"more after the capture", "capture.json", `"seq":1}}`, `"seq":1}} {}`},
	{"a null in the capture", "capture.json", `"note":""`, `"note":null`},
	{"no limits.retries", "capture.json", `,"retries":3`, ``},
	{"a hostState.changed without the end", "capture.json", sampleHostState, `"hostState":{"start":{},"changed":false}`},
	{"no hostState.changed", "capture.json", `,"changed":true`, ``},
	{"a start at +00:00", "capture.json", `"start":"2026-12-01T10:00:00Z"`, `"start":"2026-12-01T10:00:00+00:00"`},
	{"a logout outside its values", "capture.json", `"logout":"ok"`, `"logout":"partly"`},
	{"a pass2 of some", "capture.json", `"pass2":"default"`, `"pass2":"some"`},
	{"a skew at seq 0", "capture.json", `"seq":1}`, `"seq":0}`},
	{"a cap without its entries", "capture.json", `"pages":1,"entries":2`, `"pages":1`},
	{"a cap count that is not an integer", "capture.json", `"count":40`, `"count":"40"`},
	{"a cap with a negative count", "capture.json", `"count":40`, `"count":-40`},
	{"a cap with an empty collection", "capture.json", `"collection":"/redfish/v1/Systems/1/LogServices/SEL/Entries"`,
		`"collection":""`},
	{"a request line that is not JSON", "requests.jsonl", `{"seq":2`, `{seq:2`},
	{"two requests on a line", "requests.jsonl", `{"seq":2`, `{"seq":1}{"seq":2`},
	{"a header pair of one", "requests.jsonl", `["Server","x"]`, `["Server"]`},
	{"a seq repeated", "requests.jsonl", `{"seq":2,`, `{"seq":1,`},
	{"a seq that falls", "requests.jsonl", `{"seq":16,`, `{"seq":12,`},
	{"an unknown phase", "requests.jsonl", `"phase":"probe"`, `"phase":"P"`},
	{"a negative body length", "requests.jsonl", `"len":` + strconv.Itoa(len(rootBody)), `"len":-1`},
	{"a body decoded from a coding never decoded", "requests.jsonl", `"len":` + strconv.Itoa(len(rootBody)),
		`"len":` + strconv.Itoa(len(rootBody)) + `,"coding":"br"`},
	{"a negative timing", "requests.jsonl", `"dns":1,`, `"dns":-1,`},
	{"a body file above the directory", "requests.jsonl", `"file":"bodies/2.html"`, `"file":"../outside"`},
	{"a rawReason on a reason not escaped", "requests.jsonl", `"reason":"OK",`, `"reason":"OK","rawReason":true,`},
	{"a resend on a reused connection", "requests.jsonl", `"reused":false,"resent":true`, `"reused":true,"resent":true`},
	{"a raw header index past the headers", "requests.jsonl", `"rawHeaders":[2]`, `"rawHeaders":[4]`},
	{"a negative raw header index", "requests.jsonl", `"rawHeaders":[2]`, `"rawHeaders":[-1]`},
	{"a raw header index of a value not escaped", "requests.jsonl", `"rawHeaders":[2]`, `"rawHeaders":[0]`},
	{"a raw header value holding a lone backslash", "requests.jsonl", `caf\\x80`, `caf\\q80`},
	{"an unknown action", "links.jsonl", `"action":"alias"`, `"action":"A"`},
	{"a skipped link without its rule", "links.jsonl", `,"rule":"upload"`, ``},
	{"an unknown rule", "links.jsonl", `"rule":"upload"`, `"rule":"push"`},
	{"a rule on a link not skipped", "links.jsonl", `"action":"alias"`, `"action":"alias","rule":"uri"`},
	{"an empty id", "probes.jsonl", `"id":"unknown-path"`, `"id":""`},
	{"an unknown outcome", "probes.jsonl", `"outcome":"unsent"`, `"outcome":"skipped"`},
	{"a sent probe without its seq", "probes.jsonl", `,"seq":16`, ``},
	{"a seq on a probe unsent", "probes.jsonl", `"outcome":"unsent"`, `"outcome":"unsent","seq":17`},
	{"a sent probe with seq 0", "probes.jsonl", `"seq":16`, `"seq":0`},
	{"a target on a probe not applicable", "probes.jsonl", `"target":"","outcome":"not-applicable"`,
		`"target":"/redfish/v1/Sensors","outcome":"not-applicable"`},
	{"a sent probe without a target", "probes.jsonl", `"target":"/redfish/v1/Gone"`, `"target":""`},
}

func TestOpen(t *testing.T) {
	t.Run("without the marker, as a sanitized directory is", func(t *testing.T) {
		dir := writeSample(t)
		if err := os.Remove(filepath.Join(dir, marker.Name)); err != nil {
			t.Fatal(err)
		}
		opened(t, dir)
	})
	t.Run("a capture.json made before the member cap reads as one with no member cap", func(t *testing.T) {
		dir := writeSample(t)
		if err := spoilFile(dir, "capture.json", `,"maxMembers":200`, ``); err != nil {
			t.Fatal(err)
		}
		limits, err := json.Marshal(opened(t, dir).Capture.Limits)
		if err != nil || bytes.Contains(limits, []byte("maxMembers")) {
			t.Errorf("its limits read back as %s (%v), want no maxMembers", limits, err)
		}
		limits, err = json.Marshal(opened(t, writeSample(t)).Capture.Limits)
		if err != nil || !bytes.Contains(limits, []byte(`"maxMembers":200`)) {
			t.Errorf("a capture.json with its cap reads back as %s (%v), want maxMembers 200", limits, err)
		}
	})
	t.Run("an empty probes.jsonl is a probe phase never reached", func(t *testing.T) {
		dir := writeProbed(t)
		if err := os.WriteFile(filepath.Join(dir, "probes.jsonl"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if d := opened(t, dir); len(d.Probes) != 0 || len(d.Requests) != len(sampleFetches()) {
			t.Fatalf("read %d probes and %d requests, want none and %d", len(d.Probes), len(d.Requests), len(sampleFetches()))
		}
	})
	for _, f := range []string{"capture.json", "probes.jsonl"} {
		t.Run("refuses no "+f, func(t *testing.T) {
			dir := writeSample(t)
			if err := os.Remove(filepath.Join(dir, f)); err != nil {
				t.Fatal(err)
			}
			if d, err := capdir.Open(dir); err == nil {
				t.Fatalf("Open = %+v, want an error", d)
			}
		})
	}
	for _, r := range openRefusals {
		t.Run("refuses "+r.name, func(t *testing.T) {
			dir := writeProbed(t)
			if err := spoilFile(dir, r.file, r.old, r.new); err != nil {
				t.Fatal(err)
			}
			if d, err := capdir.Open(dir); err == nil {
				t.Fatalf("Open = %+v, want an error", d)
			}
		})
	}
	t.Run("a host state and session snapshots not read are absent", func(t *testing.T) {
		for _, c := range []struct {
			hostState, sessions string
			start               map[string]string
			sessionStart        *capdir.SessionCount
		}{
			{`"hostState":{}`, `"sessions":{}`, nil, nil},
			{`"hostState":{"start":{}}`, `"sessions":{"start":{"count":2,"own":true}}`, map[string]string{},
				&capdir.SessionCount{Count: 2, Own: true}},
		} {
			dir := writeSample(t)
			err := errors.Join(spoilFile(dir, "capture.json", sampleHostState, c.hostState),
				spoilFile(dir, "capture.json", sampleSessions, c.sessions))
			if err != nil {
				t.Fatal(err)
			}
			got := opened(t, dir).Capture
			want := capdir.Capture{HostState: capdir.HostState{Start: c.start}, Sessions: capdir.Sessions{Start: c.sessionStart}}
			if !reflect.DeepEqual(got.HostState, want.HostState) || !reflect.DeepEqual(got.Sessions, want.Sessions) {
				t.Errorf("%s, %s read as %+v, %+v; want %+v, %+v", c.hostState, c.sessions, got.HostState, got.Sessions,
					want.HostState, want.Sessions)
			}
		}
	})
	t.Run("every logout the format lists", func(t *testing.T) {
		for _, logout := range []string{"ok", "failed", "timeout", "none"} {
			dir := writeSample(t)
			if err := spoilFile(dir, "capture.json", `"logout":"ok"`, `"logout":"`+logout+`"`); err != nil {
				t.Fatal(err)
			}
			if got := opened(t, dir).Capture.Logout; got != logout {
				t.Fatalf("read logout %q, want %q", got, logout)
			}
		}
	})
	t.Run("Body refuses a request with no body", func(t *testing.T) {
		d := opened(t, writeSample(t))
		if body, err := d.Body(d.Requests[len(d.Requests)-1]); err == nil {
			t.Fatalf("Body = %q, want an error", body)
		}
	})
	for name, c := range map[string]struct {
		spoil func(dir string) error
	}{
		"a changed byte": {func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "bodies", "2.html"), []byte("<html>405</html>"), 0o600)
		}},
		"a byte more": {func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "bodies", "2.html"), []byte("<html>404</html>\n"), 0o600)
		}},
		"a missing file": {func(dir string) error { return os.Remove(filepath.Join(dir, "bodies", "2.html")) }},
		"a symlink out of the directory": {func(dir string) error {
			outside := filepath.Join(dir, "..", "outside")
			if err := os.WriteFile(outside, []byte("<html>404</html>"), 0o600); err != nil {
				return err
			}
			body := filepath.Join(dir, "bodies", "2.html")
			return errors.Join(os.Remove(body), os.Symlink(outside, body))
		}},
	} {
		t.Run("Body refuses "+name, func(t *testing.T) {
			dir := writeSample(t)
			if err := c.spoil(dir); err != nil {
				t.Fatal(err)
			}
			d := opened(t, dir)
			if body, err := d.Body(d.Requests[1]); err == nil {
				t.Fatalf("Body = %q, want an error", body)
			}
		})
	}
}

func spoilFile(dir, file, old, replacement string) error {
	path := filepath.Join(dir, file)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), old) {
		return os.ErrNotExist
	}
	return os.WriteFile(path, []byte(strings.Replace(string(data), old, replacement, 1)), 0o600)
}
