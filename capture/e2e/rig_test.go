// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/clock/clocktest"
	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redfish/redfishtest"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/testing/stubbmc"
)

var epoch = time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)

const failsafe = 5 * time.Second

// childFailsafe bounds a wait on the wall clock for work the machine's load stretches: a child's run, a run
// on loopback, a read of the stub. Many run at once, under the race detector too, so it ends only a hang. In
// a bubble, whose clock moves only once every goroutine in it waits, load stretches nothing: failsafe holds.
const childFailsafe = 2 * time.Minute

var mockup = redfishtest.Path(redfishtest.Rackmount)

const (
	user     = "admin"
	password = "fake-pass"
	coll     = "/redfish/v1/SessionService/Sessions"
	session1 = coll + "/1"
	system   = "/redfish/v1/Systems/437XR1138R2"
	timeout  = time.Minute
	// probeTimeout differs from timeout, so a test can tell which one held an exchange.
	probeTimeout = 90 * time.Second
)

var insecure = &tls.Config{InsecureSkipVerify: true} // the stub's certificate is made per run

// bmc is a stub serving the capture script. Outside a bubble it listens on loopback, on its own driven
// clock; in one it listens on pipes, on the bubble's clock.
type bmc struct {
	*stubbmc.Server
	clk      *clock.Driven // nil in a bubble, but a stepped one
	runClock clock.Clock   // what a run against the stub reads: clk, or the bubble's
	delays   <-chan time.Duration
	pipes    *stubbmc.Pipes // nil outside a bubble
}

// bubbles holds the T of each test run in a bubble, and whether its clock is stepped.
var bubbles sync.Map

// inBubble runs f in a synctest bubble, where time moves only once every goroutine in it waits. The
// stubs f serves listen on pipes: a socket's wait is not durably blocking, so the clock would never move.
func inBubble(f func(*testing.T)) func(*testing.T) { return bubble(f, false) }

// inStepped runs f in a bubble whose stubs, and the runs against them, are on a driven clock that f
// steps once synctest.Wait says the run waits on it.
func inStepped(f func(*testing.T)) func(*testing.T) { return bubble(f, true) }

func bubble(f func(*testing.T), stepped bool) func(*testing.T) {
	return func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bubbles.Store(t, stepped)
			defer bubbles.Delete(t)
			f(t)
		})
	}
}

func bubbled(t *testing.T) bool {
	_, ok := bubbles.Load(t)
	return ok
}

// serve is the capture script's BMC with a root and a registry collection that link nothing, so its
// crawl reaches the seeds alone; rules a case adds come first and answer before them.
func serve(t *testing.T, edit func(*stubbmc.Script)) *bmc {
	t.Helper()
	return serveMockup(t, func(sc *stubbmc.Script) {
		if edit != nil {
			edit(sc)
		}
		sc.Rules = append(sc.Rules, jsonAnswer("GET", "/redfish/v1/", 0, `{"@odata.id":"/redfish/v1/"}`),
			jsonAnswer("GET", "/redfish/v1/Registries", 0, `{"@odata.id":"/redfish/v1/Registries","Members":[]}`))
	})
}

// linkedRoot is a root that links the registries, for a run that is to log no warning of one that links nothing.
var linkedRoot = at("/redfish/v1/", rootLinking("/redfish/v1/Registries"))

// serveMockup is a BMC with a session service serving the whole mockup, as edit leaves it.
func serveMockup(t *testing.T, edit func(*stubbmc.Script)) *bmc {
	t.Helper()
	return serveBare(t, func(sc *stubbmc.Script) {
		sc.Tree = mockup
		if edit != nil {
			edit(sc)
		}
	})
}

// serveBare is a BMC with a session service and no tree, serving what edit scripts.
func serveBare(t *testing.T, edit func(*stubbmc.Script)) *bmc {
	t.Helper()
	sc := &stubbmc.Script{Auth: &stubbmc.Auth{User: user, Password: password},
		Sessions: &stubbmc.Sessions{Location: stubbmc.LocationPath, Delete: stubbmc.DeleteOK}}
	if edit != nil {
		edit(sc)
	}
	delays := make(chan time.Duration, 16)
	if stepped, ok := bubbles.Load(t); ok {
		// The bubble's clock read as epoch from the moment the stub is served, so a run that read the wall clock's time in
		// place of its clock's would be seen to. Its timers are the bubble's own, so a run that armed a wall-clock timer in
		// place of its clock's would not be: inStepped runs catch that.
		b := &bmc{runClock: clocktest.Shifted(clock.Real(), time.Until(epoch)), delays: delays, pipes: new(stubbmc.Pipes)}
		if stepped.(bool) {
			b.clk = clock.NewDriven(epoch)
			b.runClock = b.clk
		}
		b.Server = stubbmc.New(sc, stubbmc.HoldClock{Clock: b.runClock, Holds: delays})
		if err := b.StartOn(b.pipes); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.Close() })
		return b
	}
	clk := clock.NewDriven(epoch)
	s := stubbmc.New(sc, stubbmc.HoldClock{Clock: clk, Holds: delays})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &bmc{Server: s, clk: clk, runClock: clk, delays: delays}
}

// dial reaches the stub as a run would, and any other address on the stub's network.
func (b *bmc) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if b.pipes != nil {
		return b.pipes.Dial(ctx, network, addr)
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

// held waits until the run waits with the stub holding an answer back, and checks the hold is d; a run
// that ends first fails the test.
func held[T any](t *testing.T, b *bmc, done <-chan T, d time.Duration) {
	t.Helper()
	synctest.Wait()
	select {
	case r := <-done:
		t.Fatalf("the run ended before the stub held an answer: %v", r)
	case got := <-b.delays:
		if got != d {
			t.Fatalf("the stub held an answer for %v, want %v", got, d)
		}
	default:
		t.Fatal("the run waits, but the stub holds no answer")
	}
}

func addRules(rules ...stubbmc.Rule) func(*stubbmc.Script) {
	return func(sc *stubbmc.Script) { sc.Rules = append(sc.Rules, rules...) }
}

func answer(method, path string, ordinal int, status int, headers []wire.Header, body string) stubbmc.Rule {
	return stubbmc.Rule{Match: stubbmc.Match{Method: method, Path: path, Ordinal: ordinal},
		Respond: stubbmc.Respond{Status: status, Reason: http.StatusText(status), Headers: headers, Body: []byte(body)}}
}

func jsonAnswer(method, path string, ordinal int, body string) stubbmc.Rule {
	return answer(method, path, ordinal, 200, []wire.Header{
		{Name: "Content-Type", Value: "application/json"},
		{Name: "Content-Length", Value: strconv.Itoa(len(body))},
	}, body)
}

func fault(method, path string, ordinal int, f stubbmc.Fault) stubbmc.Rule {
	return stubbmc.Rule{Match: stubbmc.Match{Method: method, Path: path, Ordinal: ordinal}, Fault: f}
}

// dials records every address a run dials and reaches only the target.
type dials struct {
	mu     sync.Mutex
	b      *bmc
	target string
	seen   []string
}

func (d *dials) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d.mu.Lock()
	d.seen = append(d.seen, addr)
	d.mu.Unlock()
	if addr != d.target {
		return nil, fmt.Errorf("dial %s: not the target %s", addr, d.target)
	}
	return d.b.dial(ctx, network, addr)
}

func (d *dials) addrs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.seen)
}

func newRun(t *testing.T, b *bmc) (*capture.Run, *dials) {
	t.Helper()
	out, err := capture.MakeDir(filepath.Join(t.TempDir(), "out"), "plat", epoch)
	if err != nil {
		t.Fatal(err)
	}
	d := &dials{b: b, target: b.Addr()}
	return &capture.Run{
		Target: &url.URL{Scheme: "https", Host: b.Addr()},
		Auth:   capture.Auth{User: user, Password: password},
		// The error run sits above the request cap and latency pacing is off, so neither moves a case's timings
		// unless it sets them.
		Limits: capture.Limits{Timeout: timeout, Retries: 3, ErrorRun: 1001, MaxRequests: 1000, MaxRuntime: time.Hour,
			ReloginWindow: time.Minute, MaxBody: 1 << 20, LogPages: 2, LogEntries: 20, MaxMembers: 200, MaxLinks: 100000,
			MaxLinkBytes: 64 << 20, LatencyFactor: 0, HealthFails: 3, MaxUnhealthy: time.Hour,
			ProbeTimeout: probeTimeout},
		Clock: b.runClock, Out: out, Dial: d.dial, Resolver: noDNS(), Platform: "plat", Role: "bmc", Relay: "RELAY_",
		Insecure: true,
	}, d
}

// noDNS resolves names from the hosts file alone; a query to a name server fails.
func noDNS() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no name server in tests")
	}}
}

type result struct {
	sum capture.Summary
	err error
}

func (r result) String() string {
	return fmt.Sprintf("exit %d, stop %q, logout %v (Do: %v)", r.sum.Exit, r.sum.Stop, r.sum.Logout, r.err)
}

// launch runs r in the background, so a test can act while it is under way.
func launch(ctx context.Context, r *capture.Run) <-chan result {
	done := make(chan result, 1)
	go func() {
		sum, err := r.Do(ctx)
		done <- result{sum, err}
	}()
	return done
}

// wallLimit bounds a wait for t's work: failsafe in a bubble, childFailsafe on the wall clock.
func wallLimit(t *testing.T) time.Duration {
	if bubbled(t) {
		return failsafe
	}
	return childFailsafe
}

func finish(t *testing.T, done <-chan result) result {
	t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(wallLimit(t)):
		t.Fatal("the run did not end")
	}
	return result{}
}

func complete(t *testing.T, r *capture.Run) result {
	t.Helper()
	return finish(t, launch(t.Context(), r))
}

func wantClean(t *testing.T, res result) {
	t.Helper()
	if res.err != nil || res.sum.Exit != 0 || res.sum.Stop != "complete" {
		t.Fatalf("run = %v; want exit 0, complete", res)
	}
}

// wantEnded holds when the run and capture.json both record the exit code and stop reason.
func wantEnded(t *testing.T, res result, out string, code int, reason capdir.Stop) {
	t.Helper()
	if res.sum.Exit != code || res.sum.Stop != reason {
		t.Errorf("run = %v; want exit %d, stop %q", res, code, reason)
	}
	recordedStop(t, out, code, reason)
}

func recordedStop(t *testing.T, out string, code int, reason capdir.Stop) {
	t.Helper()
	if c := captureOf(t, out); c.Exit != code || c.Stop != reason {
		t.Errorf("capture.json has exit %d, stop %q; want %d, %q", c.Exit, c.Stop, code, reason)
	}
}

func captureOf(t *testing.T, out string) capdir.Capture {
	t.Helper()
	d, err := capdir.Open(out)
	if err != nil {
		t.Fatalf("the output does not read back: %v", err)
	}
	defer d.Close()
	return d.Capture
}

// captureFields is c's fields by their names in capture.json.
func captureFields(t *testing.T, c capdir.Capture) map[string]any {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// loggedOut holds when the stub has no session left and capture.json records the logout done.
func loggedOut(t *testing.T, b *bmc, out string) {
	t.Helper()
	noneLive(t, b)
	if logout := captureOf(t, out).Logout; logout != "ok" {
		t.Errorf("capture.json logout %q, want ok", logout)
	}
}

// unwritable puts a regular file where bodies/ was, so every later body fails to write, as root
// too; the returned function puts bodies/ back for reading.
func unwritable(t *testing.T, out string) (restore func()) {
	t.Helper()
	bodies, aside := filepath.Join(out, "bodies"), filepath.Join(t.TempDir(), "bodies")
	if err := os.Rename(bodies, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bodies, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(bodies); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(aside, bodies); err != nil {
			t.Fatal(err)
		}
	}
}

// unappendable puts a directory where the lines file name was, so every later line fails to write, as
// root too; the returned function puts the file back for reading.
func unappendable(t *testing.T, out, name string) (restore func()) {
	t.Helper()
	lines, aside := filepath.Join(out, name), filepath.Join(t.TempDir(), name)
	if err := os.Rename(lines, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lines, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(lines); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(aside, lines); err != nil {
			t.Fatal(err)
		}
	}
}

// bodiesUnwritable runs r until the stub holds an answer back a second, then fails every body write after it,
// and returns how the run ended, its output put back for reading.
func bodiesUnwritable(t *testing.T, r *capture.Run, b *bmc) result {
	t.Helper()
	w := launchWatched(t, t.Context(), r, b)
	held(t, b, w.done, time.Second)
	restore := unwritable(t, r.Out.Path)
	res := w.finish(t)
	restore()
	return res
}

func delayed(r stubbmc.Rule, d time.Duration) stubbmc.Rule {
	r.Respond.Delay = d
	return r
}

// answerThenClose answers path with an empty JSON object, then closes the connection.
func answerThenClose(path string) stubbmc.Rule {
	return answer("GET", path, 0, 200, []wire.Header{{Name: "Content-Type", Value: "application/json"},
		{Name: "Connection", Value: "close"}, {Name: "Content-Length", Value: "2"}}, "{}")
}

func loggedIn(path, location string) stubbmc.Rule {
	return answer("POST", path, 0, 201, []wire.Header{{Name: "X-Auth-Token", Value: "stub-session-token-x"},
		{Name: "Location", Value: location}, {Name: "Content-Length", Value: "2"}}, "{}")
}

func countRequests(log []stubbmc.Entry, method, target string) int {
	n := 0
	for _, e := range log {
		if e.Method == method && e.Target == target {
			n++
		}
	}
	return n
}

func lastIs(t *testing.T, b *bmc, method, target string) {
	t.Helper()
	if log := b.Log(); len(log) == 0 || log[len(log)-1].Method != method || log[len(log)-1].Target != target {
		t.Fatalf("the stub's last request is not %s %s: %+v", method, target, log)
	}
}

func noneLive(t *testing.T, b *bmc) {
	t.Helper()
	if live := liveSessions(t, b); len(live) != 0 {
		t.Fatalf("sessions left on the stub: %v", live)
	}
}

// until waits for the stub's log to satisfy cond; a run that ends first fails the test.
func until[T any](t *testing.T, b *bmc, done <-chan T, what string, cond func([]stubbmc.Entry) bool) {
	t.Helper()
	waited := make(chan error, 1)
	go func() { waited <- b.WaitLog(cond, wallLimit(t)) }()
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
	case r := <-done:
		t.Fatalf("the run ended before %s: %v", what, r)
	}
}

func sent(method, target string) func([]stubbmc.Entry) bool {
	return func(log []stubbmc.Entry) bool {
		return slices.ContainsFunc(log, func(e stubbmc.Entry) bool { return e.Method == method && e.Target == target })
	}
}

type step struct {
	stubbmc.Req
	phase capdir.Phase
}

// wholeRun is a complete session run against serve's BMC, whose crawl reaches the seeds alone.
func wholeRun(session string) []step {
	return []step{
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/"}, "session"},
		{stubbmc.Req{Method: "POST", Target: coll}, "session"},
		{stubbmc.Req{Method: "GET", Target: coll}, "session"},
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/Systems"}, "host"},
		{stubbmc.Req{Method: "GET", Target: system}, "host"},
		{stubbmc.Req{Method: "GET", Target: "/redfish"}, "crawl"},
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/$metadata"}, "crawl"},
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/odata"}, "crawl"},
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/Registries"}, "crawl"},
		{stubbmc.Req{Method: "GET", Target: "/redfish/v1/JsonSchemas"}, "crawl"},
		{stubbmc.Req{Method: "GET", Target: system}, "host"},
		{stubbmc.Req{Method: "GET", Target: coll}, "session"},
		{stubbmc.Req{Method: "DELETE", Target: session}, "session"},
	}
}

// basicRun is wholeRun under Basic auth: no login and no logout.
func basicRun() []step {
	return slices.DeleteFunc(wholeRun(""), func(s step) bool { return s.Method != "GET" })
}

func reqs(steps []step) []stubbmc.Req {
	out := make([]stubbmc.Req, len(steps))
	for i, s := range steps {
		out[i] = s.Req
	}
	return out
}

func readOut(t *testing.T, out capture.Dir) *capdir.Dir {
	t.Helper()
	d, err := capdir.Open(out.Path)
	if err != nil {
		t.Fatalf("the output does not read back: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func header(e stubbmc.Entry, name string) (string, bool) {
	for _, h := range e.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

func hasPair(pairs [][2]string, name, value string) bool {
	return slices.ContainsFunc(pairs, func(p [2]string) bool { return strings.EqualFold(p[0], name) && p[1] == value })
}

func lineFor(t *testing.T, d *capdir.Dir, method, url string) capdir.Request {
	t.Helper()
	i := slices.IndexFunc(d.Requests, func(r capdir.Request) bool { return r.Method == method && r.URL == url })
	if i < 0 {
		t.Fatalf("requests.jsonl has no %s %s", method, url)
	}
	return d.Requests[i]
}

// client reaches the stub as another client would. In a bubble it keeps no connection, whose reader
// would outlive the test.
func (b *bmc) client() *http.Client {
	limit := childFailsafe
	if b.pipes != nil {
		limit = failsafe
	}
	return &http.Client{Timeout: limit, Transport: &http.Transport{TLSClientConfig: insecure, DialContext: b.dial,
		DisableKeepAlives: b.pipes != nil}}
}

// liveSessions lists the stub's session table, read with Basic auth.
func liveSessions(t *testing.T, b *bmc) []string {
	t.Helper()
	req, err := http.NewRequest("GET", "https://"+b.Addr()+coll, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(user, password)
	resp, err := b.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var c struct {
		Members []struct {
			ID string `json:"@odata.id"`
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatalf("the session collection: %v", err)
	}
	ids := []string{}
	for _, m := range c.Members {
		ids = append(ids, m.ID)
	}
	return ids
}

// foreignSession logs in as another client would.
func foreignSession(t *testing.T, b *bmc) {
	t.Helper()
	body := fmt.Sprintf(`{"UserName":%q,"Password":%q}`, user, password)
	resp, err := b.client().Post("https://"+b.Addr()+coll, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("a foreign login got %d", resp.StatusCode)
	}
}

// refusingAddr is a loopback port bound for the test and never listened on: a connection to it is
// refused, and no other test can take it meanwhile.
func refusingAddr(t *testing.T) string {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(fd)
	t.Cleanup(func() { syscall.Close(fd) })
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(sa.(*syscall.SockaddrInet4).Port))
}

// encodings are the forms a secret could take in a file or a log line.
func encodings(secret string) []string {
	escaped, _ := json.Marshal(secret)
	var unescaped bytes.Buffer
	enc := json.NewEncoder(&unescaped)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(secret)
	forms := []string{secret, url.QueryEscape(secret), url.PathEscape(secret),
		base64.StdEncoding.EncodeToString([]byte(secret)), base64.URLEncoding.EncodeToString([]byte(secret))}
	for _, quoted := range []string{string(escaped), strings.TrimSpace(unescaped.String()), strconv.QuoteToASCII(secret)} {
		forms = append(forms, quoted[1:len(quoted)-1])
	}
	return forms
}

// noSecretsIn fails the test for each secret found in data, in any of its encodings.
func noSecretsIn(t *testing.T, where string, data []byte, secrets []string) {
	t.Helper()
	for _, s := range secrets {
		for _, form := range encodings(s) {
			if bytes.Contains(data, []byte(form)) {
				t.Errorf("%s holds the secret %q as %q", where, s, form)
			}
		}
	}
}

// noSecrets searches every file under dir for each secret.
func noSecrets(t *testing.T, dir string, secrets []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		noSecretsIn(t, p, data, secrets)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// testCertificate is a leaf for bmc.example issued by a test CA, so subject and issuer differ.
func testCertificate(t *testing.T) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	cert, leaf, _ := issueCertificate(t, &x509.Certificate{SerialNumber: big.NewInt(2),
		Subject:   pkix.Name{CommonName: "bmc.example", Organization: []string{"Tyto Test"}},
		NotBefore: epoch.Add(-time.Hour), NotAfter: epoch.Add(24 * time.Hour), DNSNames: []string{"bmc.example"}})
	return cert, leaf
}

// loopbackCertificate is a leaf for 127.0.0.1 issued by a test CA, valid from just before the epoch to notAfter, and
// the CA's certificate in PEM: what a run verifies once it trusts that CA.
func loopbackCertificate(t *testing.T, notAfter time.Time) (tls.Certificate, []byte) {
	t.Helper()
	cert, _, ca := issueCertificate(t, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "loopback"},
		NotBefore: epoch.Add(-time.Hour), NotAfter: notAfter, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}})
	return cert, ca
}

// issueCertificate is the leaf tmpl describes, issued by a test CA: the chain the stub presents, the leaf, and the CA in PEM.
func issueCertificate(t *testing.T, tmpl *x509.Certificate) (tls.Certificate, *x509.Certificate, []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Tyto Test CA"},
		NotBefore: tmpl.NotBefore, NotAfter: tmpl.NotAfter, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}, leaf,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}

func withCertificate(cert tls.Certificate) func(*stubbmc.Script) {
	return func(sc *stubbmc.Script) { sc.TLS = &stubbmc.TLS{Cert: &cert} }
}

type trip struct {
	name string
	run  func(t *testing.T)
}

// untilQuiet waits until the run has connected and the stub has closed every connection, so its log
// holds every request it will ever read.
func untilQuiet(t *testing.T, b *bmc) {
	t.Helper()
	err := b.WaitEvents(func(events []stubbmc.ConnEvent) bool {
		opened, closed := 0, 0
		for _, e := range events {
			switch e.Kind {
			case stubbmc.EventOpen:
				opened++
			case stubbmc.EventClose:
				closed++
			}
		}
		return opened > 0 && opened == closed
	}, wallLimit(t))
	if err != nil {
		t.Fatalf("the stub's connections did not all close: %v", err)
	}
}
