// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/credential"
	"github.com/sineferro/roost/internal/journal"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/wire"
)

var errRefused = errors.New("refused by policy")

// errRedacted is a request a resume never sends: its target, read back from a body as written, holds a redaction,
// and so names no path on the BMC.
var errRedacted = errors.New("its target holds a redaction")

// cancelled are the words of a request the run's own stop cut.
const cancelled = "cancelled"

var errEventStream = errors.New("event stream")

type call struct {
	method, target, from string
	phase                capdir.Phase
	body                 []byte
	creds                bool          // carries the session's token, or Basic auth
	bare                 bool          // a GET sent without credentials, as the root was in step 1
	exempt               bool          // the caps do not hold it back
	keep                 bool          // the run reads the body, so it is kept in memory as well
	links                bool          // the crawl reads links from the body, so it is kept when it can give some
	probe                bool          // sent once, through the probe transport
	once                 bool          // never sent again on a new connection: a resend may make a second session
	timeout              time.Duration // in place of --timeout, when above zero
	alive                bool          // a re-login answers it, so it is not sent again after one
	witness              bool          // asks whether the credentials are still taken, so a 401 is its answer
	unpaced              bool          // the recovery wait before it stands in for its pacing
	stale                bool          // a DELETE of an earlier run's session, which counts toward nothing
	probeID              capdir.ProbeID
	extra                []wire.Header
}

// reply is what a request got: the head when one was read whole, its Body the bytes kept, or else
// the head as far as it came; whether the request went out and any byte of an answer arrived; and
// what ended the exchange early, if anything.
type reply struct {
	resp, partial  *wire.Response
	sent, answered bool
	written        bool // the request was written whole on the connection that last carried it
	err            error
	seq            int           // the request's line; 0 when none was written
	file           *capdir.Body  // the body's file, when one was written
	fields         []wire.Header // the head's fields, whole or cut short, without the trailers
}

// capped is the stop, if any, that keeps the next request from being sent.
func (s *state) capped(ctx context.Context) *stop {
	switch {
	case s.writeErr != nil:
		return s.writeErr
	case ctx.Err() != nil:
		return stopped(capdir.StopSignal)
	case s.sent >= s.r.Limits.MaxRequests:
		return stopped(capdir.StopMaxRequests)
	case s.remaining() <= 0:
		return stopped(capdir.StopMaxRuntime)
	}
	return nil
}

// do sends c, streaming the body to its file, and records it. It returns the stop when the run must
// end, and otherwise the reply, whatever its status.
func (s *state) do(ctx context.Context, c call) (reply, *stop) {
	s.flush()
	if s.redacted(c.target) {
		return reply{err: errRedacted}, nil
	}
	if !c.exempt {
		if st := s.capped(ctx); st != nil {
			return reply{}, st
		}
	}
	if st := s.pace(ctx, c); st != nil {
		return reply{err: ctx.Err()}, st
	}
	if c.probe {
		_ = s.tc.Wire.Close() // a stale keep-alive must not lose a probe, which is never sent twice
		if st := s.aboutToProbe(c.probeID); st != nil {
			return reply{}, st
		}
	}
	x := &exchange{c: c}
	err := s.send(ctx, x)
	if s.held.on {
		s.held.sent = append(s.held.sent, x)
	} else {
		s.line(x)
	}
	var st *stop
	switch {
	case err == errRefused:
		st = stopped(capdir.StopPolicy)
	case errors.Is(err, errPin), errors.Is(err, errUntrusted):
		st = stopped(capdir.StopPin)
	case err != nil && ctx.Err() != nil:
		st = stopped(capdir.StopSignal)
	}
	return x.rep, st
}

// exchange is one request the run sends, from its sending until its line is written.
type exchange struct {
	c      call
	seq    int
	req    *wire.Request
	rep    reply // as the run goes on from it
	ex     wire.Exchange
	kept   bytes.Buffer  // the body, when the run reads it or holds the request
	file   *capdir.Body  // the body's file, once it is written
	head   [][2]string   // the head a held request's body file is written with
	fields []wire.Header // the head's fields as it came, before any trailer
	coding string        // the content coding the body is decoded from
	dec    *capdir.Decoder
	skew   *capdir.Skew
	werr   error // why the output refused the body
	// codingErr is why the body was not read whole: a coding the run cannot read, or decoded past the cap.
	codingErr error
	over      error // the body was read whole, but its scrub ran past the cap
	cut       error // why the body ended uncleanly, as the scrub was told
}

// send sends x's call, takes the body of its answer, and settles x's reply, whose error it returns.
func (s *state) send(ctx context.Context, x *exchange) error {
	c := x.c
	method, target := hook(c.method, c.target)
	x.req = &wire.Request{Method: method, Target: target, Proto: "HTTP/1.1",
		Headers: headerHook(method, target, s.headers(c)), Timeout: c.timeout, Once: c.once}
	if c.body != nil {
		x.req.Body = bytes.NewReader(c.body)
	}
	s.seq++
	x.seq = s.seq
	s.lastSend = s.r.Clock.Now()
	send := s.tc.Do
	if c.probe {
		send = s.tc.Probe
	}
	resp, ex, err := send(ctx, x.req, func(resp *wire.Response, body io.Reader) error { return s.take(x, resp, body) })
	end := s.r.Clock.Now()
	s.finished(end)
	if x.file != nil {
		killHook("body", x.seq)
	}
	if x.werr != nil {
		s.refusedWrite(x.werr)
	}
	var refused *exit.Error
	if errors.As(err, &refused) && refused.Kind == exit.Policy {
		err = errRefused
	}
	if e, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		err = s.untrusted(e)
	}
	if x.dec != nil {
		x.codingErr = cmp.Or(x.codingErr, x.dec.Err)
	}
	if err == nil {
		err = cmp.Or(x.codingErr, x.over)
	}
	if resp != nil {
		resp.Body = withoutBOM(x.kept.Bytes())
	}
	if x.fields == nil && ex.Head != nil {
		x.fields = ex.Head.Headers // a head cut short has no trailer
		s.learn(x)
	}
	x.ex = ex
	x.rep = reply{resp: resp, partial: ex.Head, sent: ex.Sent, answered: ex.Answered, written: ex.Written, err: err,
		seq: x.seq, file: x.file, fields: x.fields}
	return err
}

// take takes the body that follows the head resp of x's answer: scrubbed into its file, or kept while the run holds.
func (s *state) take(x *exchange, resp *wire.Response, body io.Reader) error {
	if s.c.Skew == nil {
		x.skew = s.skewOf(resp, x.seq)
	}
	if s.writeErr != nil {
		return nil // no line can be written now, so no body file either
	}
	x.fields = slices.Clone(resp.Headers) // the head's alone: the trailers join resp's headers as the body ends
	s.learn(x)
	stream := mediaType(resp) == "text/event-stream"
	// The scrub reads a body decoded, so it never rewrites a compressed stream; one it cannot decode is
	// never written, nor read.
	var readable bool
	if x.coding, readable = capdir.ContentCoding(wire.Values(resp.Headers, "Content-Encoding")); !readable && !stream {
		x.codingErr = capdir.ErrCoding
		_, x.werr = io.Copy(io.Discard, body)
		return x.werr
	}
	raw := body
	body = &ending{r: body, clean: func() bool { return wire.CleanEnd(raw) }}
	if x.coding != "" && !stream {
		x.dec = capdir.NewDecoder(x.coding, body, s.r.Limits.MaxBody, false)
		body = x.dec
	}
	switch {
	case stream:
		body = http.NoBody
	case x.c.keep || s.held.on || x.c.links && mayLink(resp):
		body = io.TeeReader(body, &x.kept)
	}
	if s.held.on {
		x.head = recordHeaders(resp.Headers)
		_, x.werr = io.Copy(io.Discard, &ended{r: body, cut: &x.cut})
	} else {
		var past bool
		if x.file, past, x.werr = s.bodyFile(x.seq, recordHeaders(resp.Headers), body, &x.cut, x.coding != ""); x.file != nil {
			x.file.Coding = x.coding
		}
		if past {
			x.over = wire.ErrBodyOver
		}
	}
	if x.werr == nil && stream {
		return errEventStream
	}
	return x.werr
}

// learn takes the credentials that the head of x's answer holds, which are scrubbed from the body that follows it on.
func (s *state) learn(x *exchange) {
	paths := []string{s.collection, s.session}
	if x.c.method == "POST" && x.c.phase == capdir.PhaseSession {
		token, _ := wire.Get(x.fields, "X-Auth-Token")
		s.secrets.issue(token)
		location, _ := wire.Get(x.fields, "Location")
		paths = append(paths, s.sessionPath(location))
	}
	if s.secrets.learn(x.fields, paths...) > 0 && !s.unlearned {
		s.unlearned = true
		if s.r.Log != nil {
			s.r.Log.Warn("the BMC's headers hold more credentials, or longer ones, than the capture looks for: a copy of one "+
				"elsewhere in what the BMC sends is not redacted", "looked_for", maxTaken, "longest", maxToken, "seq", x.seq)
		}
	}
}

// line writes x's line, the first with a date giving the run's clock skew.
func (s *state) line(x *exchange) {
	s.record(x)
	if x.skew != nil && s.writeErr == nil && s.c.Skew == nil {
		s.c.Skew = x.skew
	}
}

// skewOf is the clock skew resp gives, nil unless its first Date is an HTTP date: that date less the clock
// as the head is read.
func (s *state) skewOf(resp *wire.Response, seq int) *capdir.Skew {
	v, _ := wire.Get(resp.Headers, "Date")
	rest := strings.TrimLeft(v, letters)
	name := v[:len(v)-len(rest)]
	for _, f := range dateForms {
		// Parse also takes a fraction of a second and a day name in any case, which no form writes, so the date
		// must be as the form writes it; its day name need not be the date's.
		if date, err := time.Parse(f.layout, v); err == nil && strings.TrimLeft(date.Format(f.layout), letters) == rest &&
			dayName(name, f.long) {
			return &capdir.Skew{MS: date.Sub(s.r.Clock.Now()).Milliseconds(), Seq: seq}
		}
	}
	return nil
}

const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// dateForms are RFC 9110's three forms of an HTTP date, and whether each writes the day's whole name. GMT
// is written as text: a zone parsed as one would be written back in the local zone's name.
var dateForms = []struct {
	layout string
	long   bool
}{{http.TimeFormat, false}, {"Monday, 02-Jan-06 15:04:05 GMT", true}, {time.ANSIC, false}}

// dayName says whether name is a day's name as a form writes it: whole, or its first three letters.
func dayName(name string, long bool) bool {
	for d := range time.Weekday(7) {
		if n := d.String(); long && name == n || !long && name == n[:3] {
			return true
		}
	}
	return false
}

func (s *state) headers(c call) []wire.Header {
	h := []wire.Header{{Name: "Host", Value: s.r.Target.Host}}
	switch {
	case !c.creds:
	case s.r.Auth.Basic:
		cred := base64.StdEncoding.EncodeToString([]byte(s.r.Auth.User + ":" + s.r.Auth.Password))
		h = append(h, wire.Header{Name: "Authorization", Value: "Basic " + cred})
	default:
		h = append(h, wire.Header{Name: "X-Auth-Token", Value: s.token})
	}
	h = append(h, c.extra...)
	if c.body != nil {
		h = append(h, wire.Header{Name: "Content-Type", Value: "application/json"},
			wire.Header{Name: "Content-Length", Value: strconv.Itoa(len(c.body))})
	}
	return h
}

// record writes the request's line. A failure is held as a stop for the next request, so the reply in
// hand is still used.
func (s *state) record(x *exchange) {
	if s.writeErr != nil {
		return
	}
	c, req, rep, ex, file := x.c, x.req, x.rep, x.ex, x.file
	r := capdir.Request{Seq: x.seq, Phase: c.phase, Method: req.Method, URL: s.secrets.clean(req.Target),
		From: s.secrets.clean(c.from), ReqHeaders: s.secrets.recorded(req.Headers), Reused: ex.Reused,
		Resent: ex.Resent, Timing: capdir.Timing{
			DNS: millis(s.dns), Connect: millis(ex.Timing.Connect), TLS: millis(ex.Timing.TLS),
			TTFB: millis(ex.Timing.FirstByte), Total: millis(ex.Timing.Total),
		}}
	s.dns = 0
	if rep.err != nil {
		r.Error = describe(rep.err, s.r.Limits.MaxBody)
	}
	if resp := rep.resp; resp != nil {
		headers := resp.Headers
		if file != nil && file.Coding != "" {
			// The body is written decoded, so its head names no coding; the body's record keeps it.
			headers = slices.DeleteFunc(slices.Clone(headers), func(h wire.Header) bool {
				return strings.EqualFold(h.Name, "Content-Encoding")
			})
		}
		r.Status, r.Body, r.RespHeaders = resp.Status, file, s.secrets.recorded(headers)
		r.Reason, r.RawReason = capdir.EscapeNonUTF8(s.secrets.clean(resp.Reason))
		for i, h := range r.RespHeaders {
			if v, raw := capdir.EscapeNonUTF8(h[1]); raw {
				r.RespHeaders[i][1] = v
				r.RawHeaders = append(r.RawHeaders, i)
			}
		}
	}
	if err := s.w.Add(r); err != nil {
		s.refusedWrite(err)
		return
	}
	s.lastLine, s.pending = x.seq, true
	r.URL = req.Target // what the line means for the run is read from the path as sent
	s.taken(&r, c.stale)
	killHook("line", x.seq)
}

// aboutToProbe records in the journal the probe about to be sent, before it is: each attempt, so the
// line of one that never went out stays listed.
func (s *state) aboutToProbe(id capdir.ProbeID) *stop {
	if s.writeErr == nil {
		s.j.Probes = append(s.j.Probes, journal.SentProbe{ID: id})
		s.save("probe")
	}
	return s.writeErr
}

// told are the errors the run's decisions tell apart, by the fixed words a line carries for each, which
// a resume reads back. Any other error is a failure the decisions take alike.
var told = []struct {
	words string
	err   error
}{{errRefused.Error(), errRefused}, {errEventStream.Error(), errEventStream}, {"pin", errPin},
	{"untrusted", errUntrusted},
	{"timeout", wire.ErrTimeout}, {capdir.ErrCoding.Error(), capdir.ErrCoding}, {errRedacted.Error(), errRedacted}}

func bodyOver(maxBody int64) string { return fmt.Sprintf("body over %d bytes", maxBody) }

// errorOf is the error a line's words describe, which describe gives back as they are.
func errorOf(words string, maxBody int64) error {
	for _, t := range told {
		if t.words == words {
			return t.err
		}
	}
	switch {
	case words == "":
		return nil
	case words == bodyOver(maxBody):
		return wire.ErrBodyOver
	case strings.HasPrefix(words, "wire: malformed "): // as wire words each malformed answer
		return &recorded{words, wire.ErrMalformed}
	}
	return &recorded{words: words}
}

type recorded struct {
	words string
	is    error
}

func (r *recorded) Error() string { return r.words }

func (r *recorded) Unwrap() error { return r.is }

// describe is err in the fixed words a line or a report carries: a library's own words can quote
// what the BMC sent, its certificate included.
func describe(err error, maxBody int64) string {
	if r, ok := errors.AsType[*recorded](err); ok {
		return r.words
	}
	for _, t := range told {
		if errors.Is(err, t.err) {
			return t.words
		}
	}
	switch {
	case errors.Is(err, wire.ErrBodyOver):
		return bodyOver(maxBody)
	case errors.Is(err, wire.ErrMalformed):
		return err.Error() // the rule the bytes broke, never the bytes
	case errors.Is(err, wire.ErrHandshake):
		return "tls handshake failed"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "reset"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "EOF"
	case errors.Is(err, context.Canceled):
		return cancelled
	}
	return "connection failed"
}

// writeFailed holds the output's failure as the run's stop: a partial capture once the run has logged
// in, and an internal error before. A failure held already stands.
func (s *state) writeFailed() {
	if s.writeErr != nil {
		return
	}
	kind := exit.Internal
	if s.loggedIn {
		kind = exitOf(capdir.StopWriteError)
	}
	s.writeErr = &stop{capdir.StopWriteError, kind}
}

// refusedWrite holds err, a line or a body the output refused, as the run's stop. A bound of the format, which a
// resume would meet again, ends the capture saying which; any other failure is the output's.
func (s *state) refusedWrite(err error) {
	switch {
	case errors.Is(err, capdir.ErrFull):
		s.writeErr = stopped(capdir.StopMaxLog)
	case errors.Is(err, capdir.ErrBodies):
		s.writeErr = stopped(capdir.StopMaxBodies)
	case errors.Is(err, capdir.ErrLong), errors.Is(err, capdir.ErrHeader):
		s.writeErr = stopped(capdir.StopMaxLine)
	default:
		s.writeFailed()
	}
}

func millis(d time.Duration) int { return int(d / time.Millisecond) }

// get sends c as a GET with the session's credentials, unless bare, and sends it again after a failure,
// backed off, while it has retries left and has not timed out twice. It returns the last reply, which is a
// failure's when the retries ran out, and with a stop the last whose line was written.
func (s *state) get(ctx context.Context, c call) (reply, *stop) {
	c.method, c.creds = "GET", !c.bare
	if s.redacted(c.target) {
		return reply{err: errRedacted}, nil // not the BMC's failure: nothing is sent, so nothing to back off from
	}
	timeouts := 0
	var last reply
	for left := s.r.Limits.Retries; ; left-- {
		rep, st := s.attempt(ctx, c)
		if rep.seq != 0 {
			last = rep
		}
		if st != nil {
			return last, st
		}
		if !failure(rep) {
			if s.settle(rep) {
				return rep, s.recover(ctx, rep)
			}
			return rep, nil
		}
		if rep.written && errors.Is(rep.err, wire.ErrTimeout) {
			timeouts++
		}
		if st := s.recover(ctx, rep); st != nil {
			return rep, st
		}
		if left <= 0 || timeouts >= 2 {
			return rep, nil
		}
	}
}

// attempt sends c once, logging in again on a 401 to credentials as the window allows. A 401 the session outlives, or
// that comes again straight after a login the BMC took, is the resource's own answer; one that goes with a 401 to what
// the run has read before ends it, as does one under Basic auth before anything was read. With a stop it returns the
// last reply sent.
func (s *state) attempt(ctx context.Context, c call) (reply, *stop) {
	rep, st := s.do(ctx, c)
	if st != nil || !c.creds || c.witness || rep.resp == nil {
		return rep, st
	}
	if rep.resp.Status != http.StatusUnauthorized {
		if s.witness == "" && rep.err == nil && rep.resp.Status/100 == 2 && !loginless(c.target) {
			s.witness = c.target
		}
		return rep, nil
	}
	stands := false
	if s.r.Auth.Basic || s.inWindow() || s.refusing && s.witness != "" {
		if stands, st = s.stands(ctx, c.target); st != nil {
			return rep, st
		}
	}
	if !stands {
		if s.r.Auth.Basic || s.inWindow() {
			return rep, stopped(capdir.StopAuth)
		}
		if st := s.relogin(ctx); st != nil {
			return rep, st
		}
		if c.alive {
			return reply{}, nil
		}
		again, st := s.do(ctx, c)
		switch {
		case st != nil && again.seq == 0:
			return rep, st
		case st != nil:
			return again, st
		case again.resp == nil || again.resp.Status != http.StatusUnauthorized:
			return again, nil
		}
		rep = again
		if stands, st = s.stands(ctx, c.target); st != nil {
			return rep, st
		}
		if !stands {
			return rep, stopped(capdir.StopAuth)
		}
	}
	s.refusing = true
	if s.r.Log != nil {
		s.r.Log.Warn("a resource was refused with a 401, and the run goes on without it", "url", s.secrets.clean(c.target),
			"seq", rep.seq)
	}
	return rep, nil
}

// stands says whether the BMC still takes the run's credentials, a 401 to target aside: it asks again for the first
// resource it read that needs them, once. With none read yet nothing says it does not, but for Basic auth, whose first
// request is its login.
func (s *state) stands(ctx context.Context, target string) (bool, *stop) {
	switch s.witness {
	case "":
		return !s.r.Auth.Basic, nil
	case target:
		return false, nil
	}
	rep, st := s.get(ctx, call{phase: capdir.PhaseHealth, target: s.witness, witness: true})
	return rep.resp == nil || rep.resp.Status != http.StatusUnauthorized, st
}

// loginless says whether target is one of those the Redfish standard has a BMC answer without a login, so that its answer
// says nothing of the run's credentials.
func loginless(target string) bool {
	switch strings.TrimRight(target, "/") {
	case "/redfish", "/redfish/v1", "/redfish/v1/$metadata", "/redfish/v1/odata":
		return true
	}
	return false
}

// inWindow reports whether the last re-login is too recent for another.
func (s *state) inWindow() bool {
	return !s.reloginAt.IsZero() && s.r.Clock.Now().Sub(s.reloginAt) < s.r.Limits.ReloginWindow
}

// redacted says whether a resume must not request target: it holds a redaction, read back from a body as written.
func (s *state) redacted(target string) bool {
	return s.prior != nil && credential.Holds(target)
}
