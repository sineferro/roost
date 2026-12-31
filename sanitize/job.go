// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/inband"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/trace"
	"github.com/sineferro/roost/internal/variables"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/program/version"
)

// job is what a run sanitizes and how: the input read, the originals collected, and the pseudonyms drawn.
type job struct {
	*runner
	set       *rules.Set
	deny      []string
	waivers   []Waiver
	key       []byte
	opts      identity.Options
	c         *collector
	plan      *plan
	form      form
	in, inR   string
	keepLogs  bool
	dropETags bool
	lim       limits
	ignored   int

	d       *capdir.Dir
	line    []byte
	leaf    string
	ipmi    []ipmiFile
	inband  []inbandFile
	unread  []unreadText // of the in-band files, as are lost and passed
	lost    []notUnderstood
	passed  []passedText
	also    []string // the paired outputs written with the output: a trace's directory, the metrics file
	fileOut bool     // the output is the metrics file alone, which is one file
	written *written
	scanned *scanResult
	texts   *passing // of a capture and what is paired with it
	kept    []finding
	told    int // the texts of the output that no rule knows
	// unplaced are the names of the variables that no rule places.
	unplaced []string
	leftOut  []variables.Kind // of the variables that are not in the map, as their stand-ins hold a value of the input
	draft    *mapDraft
}

// read opens the input, a capture directory, and collects its originals.
func (j *job) read() error {
	dir := j.inR
	root, err := os.OpenRoot(dir)
	if err != nil {
		return exit.Usagef("the input is not a capture directory it can read")
	}
	j.temp = append(j.temp, func() { root.Close() })
	// The marker is read first, so a directory without one is refused before the rest of it is read.
	if j.line, err = capdir.ReadMarkerIn(root); err != nil {
		return exit.Usagef("the input has no usable marker%s", marker.LaterWords(err))
	}
	d, err := openIn(root, dir, j.lim, "input")
	if errors.Is(err, capdir.ErrLimit) {
		return exit.Usagef("the input passes a limit")
	}
	if err != nil {
		return exit.Usagef("the input is not a capture directory it can read%s", marker.LaterWords(err))
	}
	j.temp = append(j.temp, func() { d.Close() })
	j.d = d
	if j.ignored, err = countIgnored(root, d); errors.Is(err, errLostLines) {
		return exit.Usagef("the input says it is complete, but its requests.jsonl has lost its end: capture it again")
	} else if err != nil {
		return exit.Usagef("the input cannot be listed")
	}
	step("held", j.in)
	most := capdir.BodyLimit(d.Capture, j.lim.body)
	read := func(r capdir.Request) ([]byte, error) {
		if err := j.ctx.Err(); err != nil {
			return nil, err
		}
		if int64(r.Body.Len) > most {
			return nil, capdir.ErrLimit
		}
		return d.Body(r)
	}
	if err := j.c.collect(d, read, !j.keepLogs); err != nil {
		if errors.Is(err, errTooMany) {
			return exit.Usagef("the input holds too many identifiers")
		}
		if errors.Is(err, capdir.ErrLimit) {
			return exit.Usagef("the input passes a limit")
		}
		return exit.Usagef("the input differs from its records or passes a limit")
	}
	j.leaf = strings.ToLower(d.Capture.TLS.LeafSHA256)
	return nil
}

func (j *job) draw() error {
	c := j.c
	if err := c.addSKUs(); err != nil {
		return exit.Usagef("the input holds too many identifiers")
	}
	draw := func() (*plan, error) {
		members := names{all: c.names.all, word: c.isWord, vendor: c.isVendor}
		return buildPlan(draft{key: j.key, opts: j.opts, leaf: j.leaf, set: j.set, list: c.list, aliases: c.aliases,
			classedBy: c.classedBy, members: members, times: c.times, room: maxValueBytes - c.bytes})
	}
	p, err := draw()
	if errors.Is(err, identity.ErrIPv4Full) && c.dropShapedIPv4() {
		p, err = draw()
	}
	if p != nil {
		p.versions, p.common, p.sw.logins = c.guards.versions, c.common, c.logins
	}
	switch {
	case errors.Is(err, errTooMany):
		return exit.Usagef("the input holds too many identifiers")
	case errors.Is(err, errTooSecret):
		return exit.Usagef("the input's secrets are more than 1 MiB together, too many to look for in other spellings")
	case errors.Is(err, identity.ErrIPv4Full):
		return exit.Usagef("the input holds more IPv4 addresses than the reserved networks")
	case errors.Is(err, identity.ErrExhausted):
		return exit.Usagef("the input holds too many identifiers of one shape")
	case err != nil:
		return refusal(exit.Internal, "a pseudonym could not be drawn")
	}
	if j.form == formInband {
		inband.Mark(j.key, c.list, p.drawn)
	}
	j.plan = p
	drew(j.ctx, c.list, p)
	return nil
}

// write sweeps the input into out, and scans what it wrote.
func (j *job) write(out string) error {
	p := j.plan
	if j.form == formIPMI {
		j.texts = newPassing()
		j.written = &written{types: map[string]int{}, passed: j.texts}
		files, err := writeIPMI(out, j.ipmi, p, j.written)
		if err != nil {
			return refusal(atrest.Kind(err), "the output could not be written")
		}
		return j.scanning(out, func() (*scanResult, error) { return scanIPMI(files, j.scanOptions(j.written)) })
	}
	if j.form == formInband {
		j.written = &written{types: map[string]int{}}
		files, err := j.writeInband(out)
		if err != nil {
			return refusal(atrest.Kind(err), "the output could not be written")
		}
		return j.scanning(out, func() (*scanResult, error) { return scanInband(j.ctx, files, j.set, j.scanOptions(j.written)) })
	}
	e := &etagDrop{}
	if j.dropETags {
		var err error
		if e, err = j.droppedTags(); err != nil {
			return err
		}
		p = j.plan
	}
	j.texts = newPassing()
	w, err := write(j.ctx, out, j.line, j.d, j.c, p, e, j.texts)
	if errors.Is(err, capdir.ErrLong) || errors.Is(err, capdir.ErrHeader) {
		return exit.Usagef("a line the sweep lengthens passes the line or header limit")
	}
	if err != nil {
		return refusal(atrest.Kind(err), "the output could not be written")
	}
	j.written = w
	return j.scanning(out, func() (*scanResult, error) {
		return scanTree(j.ctx, out, j.lim, "output", j.set, j.scanOptions(j.written))
	})
}

func (j *job) scanFailed(err error) error {
	switch {
	case errors.Is(err, errTooFindings):
		return exit.Usagef("the input holds too many residual findings")
	case errors.Is(err, capdir.ErrLimit):
		return exit.Usagef("what the sweep made passes a limit")
	case err != nil:
		return refusal(exit.Internal, "the output could not be scanned")
	}
	return nil
}

func (j *job) scanOptions(w *written) scanOptions {
	return scanOptions{deny: j.deny, waivers: j.waivers, originals: j.plan.sw.spans, coded: j.plan.sw.coded,
		regenerated: j.plan.regenerated,
		kept:        w.kept, words: w.words,
		times: w.times, passed: j.texts, opaque: w.opaque, pages: w.pages, live: j.c.liveSet(),
		stamping: j.set.Files(), macs: listedPseudonyms(j.plan.macs(j.c.list)),
		guids: listedPseudonyms(j.plan.written()), products: j.c.products, logins: j.c.logins, doubts: w.doubts}
}

// unseenMatcher is the matcher of the finding that a file holds texts which the report has no room to show.
const unseenMatcher = "not-shown"

// unseen makes a finding of each file of which kept does not show all. A waiver
// gives as its length how many of the texts may be secrets, and waives no more, so one for an earlier capture covers no new ones.
func (j *job) unseen(kept []passedText) {
	for i, k := range kept {
		if k.Text != "" || slices.ContainsFunc(kept[:i], func(o passedText) bool { return o.Text == "" && o.File == k.File }) {
			continue
		}
		all, field, most := 0, "", 0
		for _, o := range kept[i:] {
			if o.Text == "" && o.File == k.File {
				if all += o.Count; o.Count > most && o.Field != "" {
					field, most = o.Field, o.Count
				}
			}
		}
		doubts := 0
		if j.texts != nil {
			doubts = j.texts.hidden[k.File]
		}
		at := Waiver{File: k.File, Matcher: unseenMatcher}
		f := finding{File: k.File, Matcher: unseenMatcher, Kind: kindNotice, SHA256: placeSum(at, kindNotice),
			Context: unseenWords(all, doubts, maskWith(j.plan.sw.masks, field), most)}
		for i, w := range j.waivers {
			enough := w.Length >= doubts
			if w.Reason, w.Length = "", 0; w == at && enough && !j.scanned.used[i] {
				j.scanned.used[i], f.Waived = true, true
				break
			}
		}
		j.scanned.findings = append(j.scanned.findings, f)
	}
}

// unseenWords say what the report does not show of a file, and what to do: all texts, doubts of them suspicious, and most of
// them of field, if of any.
func unseenWords(all, doubts int, field string, most int) string {
	of := ""
	if field != "" {
		of = fmt.Sprintf(", %d of them of the field %s", most, field)
	}
	return fmt.Sprintf("kept has no room for %d texts%s; %d may hold a secret: name in a rule file what is known, "+
		"or search the output and waive this with a length of %d", all, of, doubts, doubts)
}

type reportDoc struct {
	Report int `json:"report"`
	// Sanitizer is the build that ran: a mended sanitizer leaves the outputs of the ones before it to be made again.
	Sanitizer string `json:"sanitizer"`
	Counts    struct {
		Classes    map[string]int `json:"classes"`
		Types      map[string]int `json:"types"`
		Fallbacks  int            `json:"fallbacks"`
		Redacted   int            `json:"redacted"`
		ErrorPages int            `json:"errorPages"`
	} `json:"counts"`
	Drops         []map[string]string `json:"drops"`
	DroppedETags  []map[string]string `json:"droppedETags"`
	Findings      []finding           `json:"findings"`
	UnusedWaivers []Waiver            `json:"unusedWaivers"`
	Rules         []rules.Info        `json:"rules"`
	Pseudonyms    identity.KeyedDraw  `json:"pseudonyms"`
	OutputSHA256  string              `json:"outputSha256"`
	Review        []reviewEntry       `json:"review"`
	Ignored       int                 `json:"ignored"`
	Unread        []unreadText        `json:"unread,omitzero"`
	// MACs are the digits of the pseudonyms written for MAC addresses, by which a verify tells one from an original.
	MACs []string `json:"macs"`
	// GUIDs are those of the pseudonyms drawn for GUIDs, likewise.
	GUIDs []string `json:"guids"`
	// URLs are the texts of the output that look like a login and are none, as a waiver said, likewise.
	URLs []string     `json:"urls,omitzero"`
	Kept []passedText `json:"kept,omitzero"`
	// Unplaced are the variables of the map that no rule names by a part, which are numbered by their kind.
	Unplaced []string `json:"unplaced,omitzero"`
}

// report writes the report and returns the unwaived findings. An output that will lose its marker is hashed
// without it, as a trace output always is, whose files are named under trace/; out is empty for a run that wrote
// only paired outputs.
func (j *job) report(out, reportPath string) (int, error) {
	kept, all := j.passed, 0
	if j.texts != nil {
		j.texts.settle(j.plan.drawn)
		var list []passedText
		list, all = j.texts.kept()
		kept = append(kept, list...)
	}
	j.unseen(kept)
	open := 0
	withheld := false // an original that is still there may stand in kept too, which a notice says nothing of
	for _, f := range j.scanned.findings {
		if !f.Waived {
			open++
			withheld = withheld || f.Kind != kindNotice
		}
	}
	if open == 0 && j.form == formCapture {
		// Before the output is hashed, so the report holds the hash of what stays.
		z := capdir.Sanitized{Sanitizer: version.Build(), Rules: j.set.Files(),
			Pseudonyms: identity.Draw{Scheme: identity.Scheme}}
		if err := capdir.Stamp(out, z); err != nil {
			return 0, refusal(exit.Internal, "the output could not be stamped")
		}
	}
	isMarker := func(name string) bool { return name == marker.Name }
	var lines []string
	var err error
	switch {
	case out == "":
	case j.fileOut:
		lines, err = fileLine(out, filepath.Base(out))
	default:
		lines, err = treeLines(out, "", func(name string) bool { return open == 0 && isMarker(name) })
	}
	for _, o := range j.also {
		if err != nil {
			break
		}
		var more []string
		if info, serr := os.Stat(o); serr == nil && info.IsDir() {
			more, err = treeLines(o, "trace/", isMarker)
		} else {
			more, err = fileLine(o, "metrics.prom")
		}
		lines = append(lines, more...)
	}
	sum := hashLines(lines)
	if err != nil {
		return 0, refusal(exit.Internal, "the output could not be hashed")
	}
	p, w, c := j.plan, j.written, j.c
	masked := func(urls []string, masks func(string) [][2]int) []map[string]string {
		out := []map[string]string{}
		for _, u := range urls {
			out = append(out, map[string]string{"url": maskWith(masks, u)})
		}
		return out
	}
	// A list of nothing is written empty, never null.
	doc := reportDoc{Report: plainReport, Sanitizer: version.Build(), Findings: append([]finding{}, j.scanned.findings...),
		UnusedWaivers: append([]Waiver{}, unused(j.waivers, j.scanned.used)...), Rules: j.set.Files(),
		Pseudonyms: identity.DrawOf(j.key), OutputSHA256: sum,
		Review: append([]reviewEntry{}, j.scanned.review...), Ignored: j.ignored, Drops: masked(w.drops, p.dropMasks),
		DroppedETags: masked(w.etags, p.sw.masks), Unread: j.unread, Unplaced: j.unplaced, MACs: p.macs(c.list),
		GUIDs: p.written(),
		URLs:  c.logins.list()}
	if j.scanned.listed {
		doc.Report = reportVersion
	}
	if !withheld {
		doc.Kept, j.told = kept, all
	}
	doc.Counts.Classes, doc.Counts.Types = map[string]int{}, map[string]int{}
	doc.Counts.Redacted, doc.Counts.ErrorPages = w.redacted, w.errorPages
	for t, n := range w.types {
		// A type is a schema's name; one that is not a plain name may hold anything, so it shows as hidden.
		if strings.Trim(t, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
			t = hidden
		}
		doc.Counts.Types[maskWith(p.sw.masks, t)] += n
	}
	distinct := map[string]bool{}
	for _, o := range c.list {
		if k := string(o.Class) + "\x00" + o.Class.Canon(o.Value); !distinct[k] {
			distinct[k] = true
			doc.Counts.Classes[string(o.Class)]++
		}
	}
	doc.Counts.Fallbacks = len(c.fallbacks)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, refusal(exit.Internal, "the report could not be made")
	}
	if err := os.WriteFile(reportPath, append(data, '\n'), 0o600); err != nil {
		return 0, refusal(atrest.Kind(err), "the report could not be written")
	}
	for _, x := range j.scanned.findings {
		if class, ok := strings.CutPrefix(x.Matcher, keptPrefix); ok && x.Kind == kindKept && printedKept[identity.Class(class)] {
			j.kept = append(j.kept, x)
		}
	}
	return open, nil
}

// fileLine is the one line of an output's hash for the file at path, by name.
func fileLine(path, name string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return []string{sumLine(name, h.Sum(nil))}, nil
}

// sumLine is a file's line of an output's hash: its name, a NUL, its SHA-256 in hex and a newline.
func sumLine(name string, sum []byte) string { return name + "\x00" + hex.EncodeToString(sum) + "\n" }

// treeLines are the lines of an output's hash for each regular file of the directory, each path after prefix. A
// file skip names is left out, and a trace's header is read without its stamp.
func treeLines(dir, prefix string, skip func(name string) bool) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var names []string
	err = fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && !skip(p) {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	var lines []string
	buf := make([]byte, 32<<10)
	for _, name := range names {
		f, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		h := &headHash{h: sha256.New(), done: name != trace.File}
		_, err = io.CopyBuffer(h, struct{ io.Reader }{f}, buf) // the file alone would make a buffer of its own
		f.Close()
		if err != nil {
			return nil, err
		}
		lines = append(lines, sumLine(prefix+name, h.sum()))
	}
	return lines, nil
}

// hashLines is the SHA-256 of an output's lines, sorted.
func hashLines(lines []string) string {
	slices.Sort(lines)
	all := sha256.New()
	for _, l := range lines {
		all.Write([]byte(l))
	}
	return hex.EncodeToString(all.Sum(nil))
}
