// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/trace"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/program/version"
)

// TraceScan is a residual scan of a trace output, which holds the output's directory open from its first read
// until Close, so all it judges, reads and removes is of that one directory.
type TraceScan struct {
	Header   trace.Header
	Findings []Finding
	// Unproved are the MAC addresses in the form of a pseudonym and the GUIDs, when no report beside the trace lists those
	// written. Of a trace that is as its stamp hashed it, whose sanitizer knew its own, they are pseudonyms; of any other they
	// may be originals.
	Unproved []Finding
	// Sum is the hash of the files the trace names, each as read once for the scan, as a stamp names an output's.
	Sum string
	// Strays says the directory holds an entry the trace does not name.
	Strays bool
	// Flagged are the seqs, in order, of the lines the scan's flag picked.
	Flagged []int
	dir     string
	root    *os.Root
	handle  *os.File
	sums    map[string][sha256.Size]byte // each file the scan read, the trace's own among them
}

// ScanTrace runs on the trace at dir the residual scan sanitize runs on its trace output, with the denylist and
// waiver files when they are named; a waiver names its file as the report does, under trace/, or relative to dir.
// The trace's marker may be missing. The caller closes the scan.
//
// flag picks lines of the same read for a rule of record verify's own. A line's type is internal to this module: a caller
// outside it gives nil, which picks none, and has all the rest of the scan.
// Once ctx is done the scan stops with a usage error that wraps its own.
func ScanTrace(ctx context.Context, dir, denylist, waiverFile string, flag func(trace.Line) bool) (*TraceScan, error) {
	deny, waivers, err := lists(denylist, waiverFile)
	if err != nil {
		return nil, err
	}
	for i, w := range waivers {
		if !strings.HasPrefix(w.File, "trace/") {
			waivers[i].File = "trace/" + w.File
		}
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errTraceRead
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errTraceRead
	}
	ts := &TraceScan{dir: dir, root: root}
	if ts.handle, err = root.Open("."); err != nil {
		ts.Close()
		return nil, errTraceRead
	}
	if err := ts.scan(ctx, deny, waivers, flag); err != nil {
		ts.Close()
		return nil, cmp.Or(stopped(ctx), err)
	}
	return ts, nil
}

func (ts *TraceScan) scan(ctx context.Context, deny []string, waivers []Waiver, flag func(trace.Line) bool) error {
	lim := limits{total: capdir.DefaultTotal, body: capdir.DefaultBody}
	tr, err := readTraceRoot(ctx, ts.root, ts.dir, lim, traceCost(), true, false, false)
	if err != nil {
		return err
	}
	if z := tr.header.Sanitized; z != nil && z.Pseudonyms != nil && z.Pseudonyms.Scheme > identity.Scheme {
		return &exit.Error{Kind: exit.Usage, Err: laterScheme("trace")}
	}
	// A small error page is swept as text by sanitize, so its scan raises no notice.
	pages := map[string]bool{}
	for _, rec := range tr.recs {
		if l := rec.Line; l != nil && l.RespBody != nil && l.RespBody.File != "" &&
			errorPage(l.Status.Code, fieldPairs(l.RespHeaderList), int(l.RespBody.Stored)) {
			pages["trace/"+l.RespBody.File] = true
		}
	}
	// A trace names its rules but holds none of them, so its bodies are read for credentials by base's alone: what a
	// roost's rule replaced as a secret is a redaction there; what one kept or drew in another class needs a waiver.
	base, err := ruleSet(nil, "")
	if err != nil {
		return err
	}
	// A report that is not usable lists nothing: the trace may be raw, and what lies beside it no report of its own.
	rec, found, _ := recordedBeside(ts.dir, nil)
	guids := listedPseudonyms(rec.guids)
	if guids == nil && found {
		guids = map[string]bool{} // a run of before they were listed wrote none that the scan would report
	}
	sc, err := newScanner(scanOptions{deny: deny, waivers: waivers, pages: pages, creds: base,
		macs: listedPseudonyms(rec.macs), guids: guids, logins: writtenLogins(rec.urls)})
	if err != nil {
		return err
	}
	if err := scanPaired(sc, tr, ""); err != nil {
		return err
	}
	res, err := sc.done()
	if err != nil {
		return err
	}
	ts.Header = tr.header
	ts.Findings, ts.Unproved = res.open()
	for _, fs := range [][]Finding{ts.Findings, ts.Unproved} {
		for i := range fs {
			fs[i].File = strings.TrimPrefix(fs[i].File, "trace/")
		}
	}
	for _, rec := range tr.recs {
		if rec.Line != nil && flag != nil && flag(*rec.Line) {
			ts.Flagged = append(ts.Flagged, rec.Line.Seq)
		}
	}
	slices.Sort(ts.Flagged)
	sums := map[string][sha256.Size]byte{trace.File: tr.whole}
	for name, s := range tr.sums {
		sums[name] = s
	}
	ts.Sum, ts.sums = treeSum(sums), sums
	if ts.Strays, err = ts.strays(); err != nil {
		return errTraceRead
	}
	return nil
}

// strays says whether the directory holds an entry but the trace, its sidecars, their directory and the marker.
func (ts *TraceScan) strays() (bool, error) {
	found := false
	err := fs.WalkDir(ts.root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		_, read := ts.sums[rel]
		switch {
		case err != nil:
			return err
		case rel == ".", rel == "bodies" && d.IsDir(), rel == marker.Name && marker.Marks(d):
		case read && !d.IsDir():
		default:
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

// Marker is the head of the marker at the directory's root, read only when it is a regular file, never waiting on
// one that is not.
func (ts *TraceScan) Marker() ([]byte, error) {
	before, err := ts.root.Lstat(marker.Name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, errors.New("sanitizer: no marker file")
	}
	f, err := ts.root.OpenFile(marker.Name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if now, err := f.Stat(); err != nil || !os.SameFile(before, now) {
		return nil, errors.New("sanitizer: the marker changed")
	}
	return io.ReadAll(io.LimitReader(f, 4<<10))
}

// Unmark removes the marker of the directory scanned, through the handle held since its first read.
func (ts *TraceScan) Unmark() error { return unmarkHeld(ts.handle) }

// Close lets the directory go.
func (ts *TraceScan) Close() error {
	var err error
	if ts.handle != nil {
		err = ts.handle.Close()
	}
	return errors.Join(err, ts.root.Close())
}

// scanPaired scans the paired outputs: every string of every written trace line, then each sidecar in record order,
// one at a time, as the capture's bodies are scanned; then the metrics, line by line.
func scanPaired(s *scanner, tr *traceIn, metricsOut string) error {
	if tr != nil {
		if err := scanTraceLines(s, tr); err != nil {
			return err
		}
		// The registries are read first, as an answer may come before the registry of its attributes.
		for _, read := range []func(*scanner, *traceIn, *trace.Line, side) error{readSide, scanSide} {
			for _, rec := range tr.recs {
				if rec.Line == nil {
					continue
				}
				if err := eachSide(rec.Line, func(sd side) error { return read(s, tr, rec.Line, sd) }); err != nil {
					return err
				}
			}
			s.budget.settled()
		}
	}
	if metricsOut != "" {
		data, err := os.ReadFile(metricsOut)
		if err != nil {
			return err
		}
		n := 0
		for line := range strings.Lines(string(data)) {
			n++
			if err := s.text(where{file: "metrics.prom", path: []string{strconv.Itoa(n)}}, line,
				textOpts{shapes: true}); err != nil {
				return err
			}
		}
	}
	return nil
}

// scanTraceLines scans each record of the trace as written, the header first. The hashes are the sanitizer's own,
// of what it wrote, and the downstream fingerprint is kept by rule, so they are not read.
func scanTraceLines(s *scanner, tr *traceIn) error {
	const file = "trace/trace.jsonl"
	h := tr.header
	h.DownstreamSHA256 = ""
	// A stamp's hashes are the sanitizer's own; what else it names is scanned like any string.
	if z := h.Sanitized; z != nil {
		h.Sanitized = &trace.Sanitized{Sanitizer: z.Sanitizer, Rules: unhashed(z.Rules)}
	} else if s.opts.stamping != nil {
		h.Sanitized = &trace.Sanitized{Sanitizer: version.Build(), Rules: unhashed(s.opts.stamping)}
	}
	// Each record is marshalled and scanned in turn, so no copy of every line is held at once.
	n := 0
	scan := func(d any) error {
		n++
		data, err := json.Marshal(d)
		if err != nil {
			return err
		}
		return (&jsonScan{s: s, file: file, prefix: []string{strconv.Itoa(n)}, trace: true}).run(data)
	}
	if err := scan(h); err != nil {
		return err
	}
	for _, rec := range tr.recs {
		var d any
		switch {
		case rec.Line != nil:
			l := *rec.Line
			for _, bp := range []**trace.Body{&l.ReqBody, &l.RespBody} {
				if *bp == nil {
					continue
				}
				b := **bp
				b.SHA256, b.Parts = "", slices.Clone(b.Parts)
				for i := range b.Parts {
					b.Parts[i].SHA256 = ""
				}
				*bp = &b
			}
			if err := scanCredHeaders(s, where{file: file, path: []string{strconv.Itoa(n + 1)}}, &l); err != nil {
				return err
			}
			d = l
		case rec.Gap != nil:
			d = rec.Gap
		case rec.Stop != nil:
			d = rec.Stop
		default:
			d = rec.Role
		}
		if err := scan(d); err != nil {
			return err
		}
	}
	return nil
}

// scanCredHeaders records each header of line l, at w, that is a credential's and holds one that is not redacted. A
// challenge is a server's, and holds none.
func scanCredHeaders(s *scanner, w where, l *trace.Line) error {
	for _, hs := range headerLists(l) {
		for i, f := range hs.fields {
			name, v := string(f.Name), string(f.Value)
			if v == "" || credential.Marked(v) || credential.Challenge(name) || !secretHeader(s.opts.creds, name) {
				continue
			}
			at := where{file: w.file, path: slices.Concat(w.path, hs.path, []string{strconv.Itoa(i), "1"})}
			if err := s.addCred(at, name, 0, len(v), placeNote(len(v))); err != nil {
				return err
			}
		}
	}
	return nil
}

// readSide settles whether one sidecar is decoded, and reads the attributes it types Password where it is a registry.
func readSide(s *scanner, tr *traceIn, l *trace.Line, sd side) error {
	data, err := tr.load(sd.file)
	if err != nil {
		return err
	}
	ob := s.budget.first(tr.idx[sd.file], fieldPairs(sd.headers), data)
	if !sd.resp || sd.part > 0 || ob.opaque {
		return nil
	}
	typ, _ := rules.TypeOf(leading(ob.plain))
	return s.learn(typ, "trace/"+sd.file, string(l.RawPath), ob.plain)
}

// scanSide scans one sidecar of the trace's output: one that is one JSON document as a capture's body is, with no rule
// exempting any of it, and any other piece by piece, as the sweep took it.
func scanSide(s *scanner, tr *traceIn, l *trace.Line, sd side) error {
	raw, err := tr.load(sd.file)
	if err != nil {
		return err
	}
	file, headers := "trace/"+sd.file, fieldPairs(sd.headers)
	ob := s.budget.open(tr.idx[sd.file], headers, raw)
	data := ob.plain
	if !ob.opaque && !sd.resp {
		for _, f := range tr.fieldsOf(s.attrIndex, l, sd, data) {
			if !f.open() {
				continue
			}
			w, at := where{file: file, path: f.path, index: f.index}, f.start
			if f.path != nil {
				at = 0
			}
			if err := s.addCred(w, f.name, at, f.size, placeNote(f.size)); err != nil {
				return err
			}
		}
	}
	if !ob.opaque && validJSON(data) {
		return s.scanBody(file, string(l.RawPath), l.Status.Code, headers, ob, nil, sd.resp)
	}
	if ob.opaque || s.opts.opaque[file] {
		note := "the body is encoded, and was not decoded: redacted whole"
		if !credential.Marked(string(raw)) {
			note = "the body is encoded, and was not decoded: not read"
		}
		if err := s.notice(file, "encoded", note); err != nil || ob.opaque {
			return err
		}
	}
	if len(data) == 0 {
		return nil
	}
	pieces := piecesOf(sideType(l, sd), data)
	// A page the input read as none was swept with the notice the input gives it.
	page := sd.resp && errorPage(l.Status.Code, headers, len(data)) && (s.opts.pages == nil || s.opts.pages[file])
	if note := piecesNote(data, pieces); !page || note != noteText {
		if err := s.notice(file, "not-json", note); err != nil {
			return err
		}
	}
	for n, pc := range pieces {
		w := where{file: file}
		if len(pieces) > 1 {
			w.path, w.index = []string{strconv.Itoa(n)}, []bool{true}
		}
		if pc.doc == nil {
			in := string(data[pc.start:pc.end])
			if err = s.pairs(w, in, func(n int) int { return n }); err == nil {
				err = s.text(w, in, textOpts{shapes: true})
			}
		} else {
			err = (&jsonScan{s: s, file: file, prefix: w.path, piece: len(w.path) > 0, body: true, trace: true, request: !sd.resp,
				cred: s.opts.creds.For(string(l.RawPath), s.oem)}).run(pc.doc)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// noteText is the notice of a body that is all text.
const noteText = "the body is not JSON: swept as text"

// piecesNote says how a body that is not one JSON document was read, of data as written: what could not be read is a
// redaction there, or, in a trace that was not sanitized, stands.
func piecesNote(data []byte, pieces []piece) string {
	docs, lost, gone := 0, false, false
	for _, pc := range pieces {
		if pc.doc != nil {
			docs++
		}
		lost = lost || pc.lost
		gone = gone || pc.doc == nil && credential.Marked(string(data[pc.start:pc.end]))
	}
	switch {
	case lost:
		return "the body could not be read to its end: part of it is not read"
	case docs > 0 && gone:
		return "the body is not whole JSON: its whole members swept, the rest redacted"
	case docs > 0:
		return "the body is not one JSON document: each document in it swept, and the rest as text"
	case gone && len(pieces) == 1:
		return "the body is not read as text or JSON: redacted whole"
	case !utf8.Valid(data):
		return "the body is not text: swept as its bytes"
	}
	return noteText
}
