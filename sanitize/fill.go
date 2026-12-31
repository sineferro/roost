// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/variables"
	"github.com/sineferro/roost/program/exit"
)

// Filling is what a fill is told.
type Filling struct {
	// In is a sanitized output, whose map stands beside it, or is Map.
	In, Map string
	// Values is a YAML file with values for variables of the map, and Out the new output, with its map and report beside it.
	Values, Out string
	// Key, if it is given, is a key by which the variables that Values does not set are drawn anew. Without it they stay.
	Key string
}

var errOther = exit.Usagef("the map is not of this capture, or the capture was changed after it was made")

// Fill writes a sanitized output again with other values for its variables. In the new one the value of a variable stands at each
// place of it in the form that the place has, and all that follows from it as well. It searches for nothing.
func Fill(ctx context.Context, f Filling) (err error) {
	r := &runner{ctx: ctx, clk: runClock(clock.Real())}
	return r.execute(func() error { return r.fill(f) })
}

func (r *runner) fill(f Filling) error {
	in, frm, m, err := openMapped(f.In, f.Map)
	if err != nil {
		return err
	}
	if f.Values == "" || f.Out == "" {
		return exit.Usagef("--values and --out are required")
	}
	data, err := atrest.ReadFile(f.Values, variables.MaxValues)
	if err != nil {
		return exit.Usagef("--values is no file that can be read")
	}
	given, err := variables.ParseValues(data)
	if err != nil {
		return exit.Usagef("--values %w", err)
	}
	vars, err := m.With(given)
	if err != nil {
		return exit.Usagef("--values: %w", err)
	}
	if f.Key != "" {
		key, err := readKey(f.Key)
		if err != nil {
			return err
		}
		if vars, err = redrawn(m, vars, given, key); err != nil {
			return err
		}
	}
	out, err := resolve(f.Out)
	if err != nil || inside(out, in) || inside(in, out) || exists(out) || exists(out+mapSuffix) || exists(out+reportSuffix) {
		return exit.Usagef("--out must be a new path outside --in, with no map or report beside it")
	}
	docs, _, err := documents(in, frm)
	if err != nil {
		return exit.Usagef("--in cannot be read")
	}
	w := &refill{was: m.Variables, now: vars, docs: docs, files: map[string]variables.File{}}
	for _, x := range m.Files {
		w.files[x.Name] = x
	}
	if err := w.certificates(); err != nil {
		return err
	}
	if err := variables.Distinct(w.now); err != nil {
		return exit.Usagef("--values: %w", err)
	}
	if err := w.rewrite(); err != nil {
		return err
	}
	if err := stopped(r.ctx); err != nil {
		return err
	}
	if w.joins() {
		return exit.Usagef("two resources of the capture would have the same URL: a value stands there already")
	}
	return r.writeFilled(w, m, in, f.Out, frm)
}

// openMapped is a sanitized output with its map.
func openMapped(dir, at string) (string, form, *variables.Map, error) {
	if dir == "" {
		return "", 0, nil, ErrNoInput
	}
	in, err := resolve(dir)
	if err != nil {
		return "", 0, nil, exit.Usagef("--in is not usable")
	}
	frm, err := detect(in)
	if err != nil {
		return "", 0, nil, exit.Usagef("--in is no capture directory, IPMI directory or directory of in-band output")
	}
	if holdsMarker(in) {
		return "", 0, nil, exit.Usagef("--in is not sanitized, or its run had findings: it still has its marker")
	}
	m, err := readMapFile(cmp.Or(at, in+mapSuffix))
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0, nil, exit.Usagef("there is no map beside --in: name it with --map, or sanitize the raw capture again")
	}
	if err != nil {
		return "", 0, nil, &exit.Error{Kind: exit.Usage, Err: err}
	}
	return in, frm, m, nil
}

func readMapFile(path string) (*variables.Map, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return variables.Read(f)
}

// VariablesOf writes the variables of the sanitized output at dir, whose map is at, or beside it, as a file of values to begin
// from.
func VariablesOf(dir, at string, to io.Writer) error {
	_, _, m, err := openMapped(dir, at)
	if err != nil {
		return err
	}
	_, err = to.Write(m.Values())
	return err
}

// redrawn are vars with those that are not given drawn from the key.
func redrawn(m *variables.Map, vars []variables.Variable, given map[string]string, key []byte) ([]variables.Variable, error) {
	var at []int
	var list []identity.Original
	for i, v := range vars {
		o := identity.Original{Value: v.Value}
		switch v.Kind {
		case variables.MAC:
			o.Class = identity.MAC
		case variables.UUID, variables.Hex:
			if o.Class = identity.UUID; len(v.Digits()) != hwid.UUIDDigits {
				o.Class = identity.Serial
			}
		case variables.IP:
			o.Class = identity.IP
		case variables.Host, variables.Words:
			o.Class = identity.Name
			o.Value = strings.NewReplacer(".", "-", "@", "-").Replace(v.Value)
		case variables.User:
			o.Class = identity.Account
		case variables.Domain:
			o.Class, o.Domain = identity.Name, true
		case variables.Number:
			o.Class, o.Number = identity.Serial, true
		case variables.Serial:
			o.Class = identity.Serial
		default:
			continue
		}
		if _, ok := given[v.Name]; ok || v.From != "" {
			continue
		}
		at, list = append(at, i), append(list, o)
	}
	drawn, err := identity.Pseudonyms(key, list, (&settings{}).draw())
	if err != nil {
		return nil, exit.Usagef("the variables that --values leaves cannot be drawn from the key")
	}
	out := slices.Clone(vars)
	for k, i := range at {
		if out[i].Value = drawn[k]; len(out[i].Digits()) != len(vars[i].Digits()) {
			out[i].Value = vars[i].Value
		}
	}
	return m.Followed(out, given), nil
}

// refill is a fill of the documents of an output.
type refill struct {
	was, now []variables.Variable
	docs     []document
	files    map[string]variables.File
	certs    [][2]string // each certificate, by its number less 1, before and after
	sizes    map[string][2]bodySize
	texts    []string // of docs, as they become
}

type bodySize struct {
	n   int
	sum string
}

// certificates makes the certificates of the output again, with the names that the variables give, and sets their hashes.
func (w *refill) certificates() error {
	for i := range w.docs {
		_, found := takeCerts(w.docs[i].text)
		for k, c := range w.files[w.docs[i].name].Certs {
			if k >= len(found) || found[k].start != c.Start || found[k].end != c.End || c.Number > len(w.certs)+1 {
				return errOther
			}
			if c.Number == len(w.certs)+1 {
				w.certs = append(w.certs, [2]string{found[k].pem, ""})
			}
			if w.certs[c.Number-1][0] != found[k].pem {
				return errOther
			}
		}
	}
	if len(w.certs) == 0 {
		return nil
	}
	mark, err := newMarking(w.was)
	if err != nil {
		return errOther
	}
	at := map[string]int{}
	for i, v := range w.now {
		at[v.Name] = i
	}
	for i := range w.certs {
		var failed error
		again, err := identity.Reissued(w.certs[i][0], func(_, value string) string {
			out, _, err := replace.Refill(value, mark.r.Text(value).Replaced, valueOf(w.was), valueOf(w.now))
			failed = errors.Join(failed, err)
			return out
		})
		if err != nil || failed != nil {
			return errOther
		}
		w.certs[i][1] = again
		for _, p := range prints(again, i+1) {
			if k, ok := at[p.Name]; ok {
				w.now[k].Value = p.Value
			}
		}
	}
	return nil
}

func valueOf(vars []variables.Variable) func(int) string {
	return func(i int) string { return vars[i].Value }
}

// extra is a place of a text that is no variable's, with what is to stand there: a certificate, by its number, what is hidden,
// which only moves with what stands before it, or the length or the hash of a body.
type extra struct {
	start, end int
	now        string
	cert       int
	breaks     string
	hidden     bool
}

// rewrite makes the texts anew: the bodies, and then the lines that tell how long each is.
func (w *refill) rewrite() error {
	w.texts, w.sizes = make([]string, len(w.docs)), map[string][2]bodySize{}
	files := make([]variables.File, len(w.docs))
	do := func(i int, d *document, more []extra) (err error) {
		w.texts[i], files[i], err = w.text(d.text, w.files[d.name], more)
		return err
	}
	err := eachDocument(w.docs, func(i int, d *document) error {
		if d.name == requestsFile {
			return nil
		}
		return do(i, d, nil)
	})
	if err != nil {
		return err
	}
	sized := func(data []byte) bodySize {
		sum := sha256.Sum256(data)
		return bodySize{len(data), hex.EncodeToString(sum[:])}
	}
	for i, d := range w.docs {
		if w.texts[i] != d.text && d.name != requestsFile {
			w.sizes[d.name] = [2]bodySize{sized(d.stored(d.text)), sized(d.stored(w.texts[i]))}
		}
	}
	for i, d := range w.docs {
		if d.name == requestsFile {
			if err := do(i, &w.docs[i], w.lengths(d.text)); err != nil {
				return err
			}
		}
	}
	for i, d := range w.docs {
		files[i].Name = d.name
		w.files[d.name] = files[i]
	}
	return nil
}

// joins says whether two requests of one URL have become of it that were of two.
func (w *refill) joins() bool {
	was := map[string]string{}
	for i, d := range w.docs {
		if d.name != requestsFile {
			continue
		}
		now := slices.Collect(strings.Lines(w.texts[i]))
		for k, line := range slices.Collect(strings.Lines(d.text)) {
			var a, b struct {
				URL string `json:"url"`
			}
			if json.Unmarshal([]byte(line), &a) != nil || json.Unmarshal([]byte(now[k]), &b) != nil {
				return true
			}
			if first, ok := was[b.URL]; ok && first != a.URL {
				return true
			}
			was[b.URL] = a.URL
		}
	}
	return false
}

// stored is the file of a document with the text.
func (d *document) stored(text string) []byte {
	if d.from != nil {
		return d.from.out(d.data, []byte(text))
	}
	return []byte(text)
}

var (
	bodyRecord = regexp.MustCompile(`"body":\{"file":"([^"\\]+)","len":([0-9]+),"sha256":"([0-9a-f]{64})"`)
	lengthSent = regexp.MustCompile(`(?i)\["content-length","([0-9]+)"\]`)
)

// lengths are the places in requests.jsonl of the length and the hash of each body that changed.
func (w *refill) lengths(text string) []extra {
	var out []extra
	at := 0
	for line := range strings.Lines(text) {
		if m := bodyRecord.FindStringSubmatchIndex(line); m != nil {
			if size, ok := w.sizes[line[m[2]:m[3]]]; ok {
				answer := max(strings.Index(line, `"respHeaders":`), 0)
				for _, h := range lengthSent.FindAllStringSubmatchIndex(line[answer:m[0]], -1) {
					if s, e := answer+h[2], answer+h[3]; line[s:e] == strconv.Itoa(size[0].n) {
						out = append(out, extra{start: at + s, end: at + e, now: strconv.Itoa(size[1].n)})
					}
				}
				out = append(out, extra{start: at + m[4], end: at + m[5], now: strconv.Itoa(size[1].n)},
					extra{start: at + m[6], end: at + m[7], now: size[1].sum})
			}
		}
		at += len(line)
	}
	return out
}

// text is t with the places of its file and more rewritten, and the file as it is then.
func (w *refill) text(t string, f variables.File, more []extra) (string, variables.File, error) {
	out := variables.File{Name: f.Name}
	var places []replace.Found
	for _, p := range f.Places {
		if p.Value < 0 {
			more = append(more, extra{start: p.Start, end: p.End, hidden: true})
		} else {
			places = append(places, p)
		}
	}
	for _, c := range f.Certs {
		more = append(more, extra{start: c.Start, end: c.End, cert: c.Number, breaks: c.Break,
			now: pemPlace{breaks: c.Break}.write(w.certs[c.Number-1][1])})
	}
	for i := range more {
		e := &more[i]
		if e.start < 0 || e.end > len(t) || e.end < e.start {
			return "", out, errOther
		}
		if e.hidden {
			if e.now = t[e.start:e.end]; !credential.Marked(e.now) {
				return "", out, errOther
			}
		}
		places = append(places, replace.Found{Start: e.start, End: e.end, Value: len(w.was) + i})
	}
	slices.SortStableFunc(places, inOrder)
	value := func(vars []variables.Variable, own func(extra) string) func(int) string {
		return func(i int) string {
			if i < len(vars) {
				return vars[i].Value
			}
			return own(more[i-len(vars)])
		}
	}
	text, places, err := replace.Refill(t, places, value(w.was, func(e extra) string { return t[e.start:e.end] }),
		value(w.now, func(e extra) string { return e.now }))
	if err != nil {
		return "", out, errOther
	}
	for _, p := range places {
		if p.Value < len(w.was) {
			out.Places = append(out.Places, p)
			continue
		}
		switch e := more[p.Value-len(w.was)]; {
		case e.hidden:
			p.Value = -1
			out.Places = append(out.Places, p)
		case e.cert > 0:
			out.Certs = append(out.Certs, variables.Cert{Start: p.Start, End: p.End, Number: e.cert, Break: e.breaks})
		}
	}
	return text, out, nil
}

// inOrder orders places as they stand in their text.
func inOrder(a, b replace.Found) int {
	x, _ := a.Place()
	y, _ := b.Place()
	return cmp.Compare(x, y)
}

// writeFilled writes the output at in as w has it to out, marked until it is whole, and its map and its report beside it.
func (r *runner) writeFilled(w *refill, m *variables.Map, in, path string, frm form) error {
	failed := func(err error) error { return refusal(atrest.Kind(err), "the output could not be written") }
	now := r.clk.Now()
	dir, err := atrest.Open("", path, "sanitized", now)
	if err != nil {
		return err
	}
	out := dir.Path
	r.undo = append(r.undo, removing(out))
	if err := marker.Create(out, marker.Sanitize, capdir.Format, now); err != nil {
		return failed(err)
	}
	texts := map[string][]byte{}
	for i, d := range w.docs {
		texts[d.name] = d.stored(w.texts[i])
	}
	if frm == formCapture {
		if texts[captureFile], err = w.captureFile(in); err != nil {
			return err
		}
	}
	if err := copyWith(in, out, texts); err != nil {
		return failed(err)
	}
	next := &variables.Map{Variables: w.now}
	for _, f := range m.Files {
		if _, ok := texts[f.Name]; ok {
			next.Files = append(next.Files, w.files[f.Name])
		}
	}
	if len(next.Files)+1 < len(m.Files) {
		return errOther // it has places in a file that is not there
	}
	report, err := os.ReadFile(in + reportSuffix)
	if err == nil {
		text, _, err := w.text(string(report), w.files[reportFile], nil)
		var file variables.File
		if err == nil {
			text, file, err = w.text(string(report), w.files[reportFile], keptLengths(string(report), text))
		}
		if err != nil {
			return exit.Usagef("the report beside --in is not the one that was written with the map")
		}
		lines, err := treeLines(out, "", func(name string) bool { return name == marker.Name })
		if err != nil {
			return failed(err)
		}
		text = outputSum.ReplaceAllString(text, `"outputSha256": "`+hashLines(lines)+`"`)
		file.Name = reportFile
		next.Files = append(next.Files, file)
		r.undo = append(r.undo, func() { os.Remove(out + reportSuffix) })
		if err := atrest.WriteFile(out+reportSuffix, []byte(text)); err != nil {
			return failed(err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return exit.Usagef("the report beside --in cannot be read")
	}
	var b bytes.Buffer
	if err := next.Write(&b); err != nil {
		return failed(err)
	}
	r.undo = append(r.undo, func() { os.Remove(out + mapSuffix) })
	if err := atrest.WriteFile(out+mapSuffix, b.Bytes()); err != nil {
		return failed(err)
	}
	return unmark(out)
}

var keptEntry = regexp.MustCompile(`"text": ("(?:[^"\\]|\\.)*"),\n *"length": ([0-9]+)`)

// keptLengths are the places in the report was of the lengths of the kept texts that are longer or shorter in now. Such a length
// is that of the text before it was made valid UTF-8 for the report, so it is moved and not counted.
func keptLengths(was, now string) []extra {
	var out []extra
	then := keptEntry.FindAllStringSubmatch(now, -1)
	for i, at := range keptEntry.FindAllStringSubmatchIndex(was, -1) {
		var a, b string
		n, err := strconv.Atoi(was[at[4]:at[5]])
		if i >= len(then) || err != nil || json.Unmarshal([]byte(was[at[2]:at[3]]), &a) != nil ||
			json.Unmarshal([]byte(then[i][1]), &b) != nil {
			return nil
		}
		if len(a) != len(b) {
			out = append(out, extra{start: at[4], end: at[5], now: strconv.Itoa(n + len(b) - len(a))})
		}
	}
	return out
}

var outputSum = regexp.MustCompile(`"outputSha256": "[0-9a-f]{64}"`)

// captureFile is the new capture.json, with the tag and the stamp of the one at in.
func (w *refill) captureFile(in string) ([]byte, error) {
	root, err := os.OpenRoot(in)
	if err != nil {
		return nil, errOther
	}
	defer root.Close()
	was, err := capdir.ReadCapture(root)
	if err != nil {
		return nil, errOther
	}
	i := slices.IndexFunc(w.docs, func(d document) bool { return d.name == captureFile })
	var c capdir.Capture
	if err := json.Unmarshal([]byte(w.texts[i]), &c); err != nil {
		return nil, errOther
	}
	// Its maps are written in the order of their keys, which the values may have changed.
	view, err := captureView(c)
	if err != nil {
		return nil, errOther
	}
	if view != w.texts[i] {
		mark, err := newMarking(w.now)
		if err != nil {
			return nil, errOther
		}
		f := variables.File{Name: captureFile}
		if f.Places, err = mark.places(view); err != nil {
			return nil, errOther
		}
		w.files[captureFile] = f
	}
	c.Family, c.States, c.Unit, c.Sanitized = was.Family, was.States, was.Unit, was.Sanitized
	line, err := capdir.CaptureLine(c)
	if err != nil {
		return nil, exit.Usagef("a line that the values lengthen passes the line limit")
	}
	return line, nil
}

// copyWith copies the directory from to the one at to, with the files of texts as they are there.
func copyWith(from, to string, texts map[string][]byte) error {
	src, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer dst.Close()
	return fs.WalkDir(src.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p == ".":
			return nil
		case e.IsDir():
			return dst.Mkdir(p, 0o700)
		case !e.Type().IsRegular():
			return fmt.Errorf("%w: no regular file", errInput)
		}
		data, ok := texts[filepath.ToSlash(p)]
		if !ok {
			if data, err = src.ReadFile(p); err != nil {
				return err
			}
		}
		return dst.WriteFile(p, data, 0o600)
	})
}

// filledValues are the values of the variables of a map that are no stand-ins of a run's, as Variable.Canon gives them.
type filledValues map[string]bool

// is says whether text is one of the values, in any notation.
func (g filledValues) is(text string) bool {
	if len(g) == 0 {
		return false
	}
	if a, err := netip.ParseAddr(text); err == nil && g[a.String()] {
		return true
	}
	return g[strings.ToLower(text)] || g[string(hwid.ReadAny(text))]
}

// in says whether one of the values that are names stands in text as a word.
func (g filledValues) in(text string) bool {
	low := strings.ToLower(text)
	if g[low] {
		return true
	}
	for i, r := range low {
		if (r == '.' || r == '@') && (g[low[:i]] || g[strings.TrimSuffix(low[i+1:], ".")]) {
			return true
		}
	}
	return false
}

// givenBeside are the values in the map beside the output at in that a fill gave, with the certificates that it made, and the
// names of their variables. There are none without a map.
func givenBeside(in string) (filledValues, []string, error) {
	abs, err := filepath.Abs(in)
	if err != nil {
		return nil, nil, exit.Usagef("--in is not usable")
	}
	m, err := readMapFile(abs + mapSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, exit.Usagef("beside --in: %w", err)
	}
	g := filledValues{}
	var names []string
	for _, v := range m.Variables {
		if drawnForm(v) {
			continue
		}
		g[v.Canon()] = true
		// The stand-in of a serial number or of a GUID has no form by which to tell.
		if len(v.Digits()) >= hwid.UUIDDigits || slices.Contains([]variables.Kind{variables.MAC, variables.IP,
			variables.Host, variables.Words, variables.Domain, variables.User}, v.Kind) {
			names = append(names, v.Name)
		}
	}
	return g, names, nil
}

// drawnForm says whether the value of v is in the form that a run draws its stand-ins in.
func drawnForm(v variables.Variable) bool {
	switch v.Kind {
	case variables.MAC:
		return identity.MAC.Drawn(v.Value) || identity.Serial.Drawn(string(v.Digits()))
	case variables.UUID, variables.Hex:
		return identity.Serial.Drawn(string(v.Digits()))
	case variables.IP:
		return identity.IP.Drawn(v.Value)
	case variables.Host, variables.Words, variables.Domain, variables.User:
		return standInPart.FindString(v.Value) == v.Value
	}
	return false
}
