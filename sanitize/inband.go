// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/inband"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
	"github.com/sineferro/roost/program/exit"
)

const (
	// maxInbandFile bounds what one tool printed, and maxDevices a listing of /sys/devices, which has a line for each file
	// of each device and each processor. A run reads one file of each tool, so together they bound its input.
	maxInbandFile = 16 << 20
	maxDevices    = 256 << 20
)

// inbandFile is what one tool printed.
type inbandFile struct {
	tool inband.Tool
	data []byte
}

// unreadText is a kind of text in an in-band file that no reader knows, and that was redacted: how often it was met, and its
// length and shape, in which A is a capital letter, a a small one and 9 a digit. The entry with no place counts the rest.
type unreadText struct {
	File   string `json:"file"`
	Place  string `json:"place"`
	Shape  string `json:"shape"`
	Length int    `json:"length"`
	Count  int    `json:"count"`
}

// passedText is a text that an output of in-band output holds as it came, for a person to read: the field it stands in, its
// first bytes, its length and how often it was met. The entry with no field counts the rest.
type passedText struct {
	File   string `json:"file"`
	Field  string `json:"field"`
	Text   string `json:"text"`
	Length int    `json:"length"`
	Count  int    `json:"count"`
}

// notUnderstood is how much of an in-band file no reader knew.
type notUnderstood struct {
	file                string
	values, bytes, size int
}

// tell says of each in-band file how much of it was redacted as not understood.
func (r *runner) tell(files []notUnderstood) {
	for _, f := range files {
		if r.stderr == nil || f.values == 0 {
			continue
		}
		most := ""
		if 2*f.bytes > f.size {
			most = ", which is most of the file: it may not be as the tool printed it, as when its tabs became spaces"
		}
		fmt.Fprintf(r.stderr, "%s: %s: %d values of %d bytes in all were not understood and are redacted%s\n", r.name, f.file,
			f.values, f.bytes, most)
	}
}

// inbandNames are the files that make a directory one of in-band output.
func inbandNames() []string {
	var names []string
	for _, t := range inband.Tools {
		names = append(names, string(t))
	}
	return names
}

// toolFiles are the file of each tool: those named, or each that has its tool's name.
func toolFiles(named map[string]string) (map[inband.Tool]string, error) {
	files := map[inband.Tool]string{}
	if len(named) == 0 {
		for _, t := range inband.Tools {
			files[t] = string(t)
		}
		return files, nil
	}
	for file, name := range named {
		t := inband.Tool(name)
		if !slices.Contains(inband.Tools, t) {
			return nil, exit.Usagef("--tools names a tool that is none of %s", strings.Join(inbandNames(), ", "))
		}
		if _, twice := files[t]; twice {
			return nil, exit.Usagef("--tools names two files of one tool")
		}
		if !filepath.IsLocal(file) {
			return nil, exit.Usagef("--tools names a file outside --in")
		}
		files[t] = file
	}
	return files, nil
}

// readInband reads the file of each tool in the directory at path. One that named names must be there. It counts the entries
// of the directory it leaves out.
func readInband(path string, named map[string]string) (files []inbandFile, ignored int, err error) {
	from, err := toolFiles(named)
	if err != nil {
		return nil, 0, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, 0, errInput
	}
	defer root.Close()
	read := map[string]bool{}
	for _, t := range inband.Tools {
		file, ok := from[t]
		if !ok {
			continue
		}
		if _, err := root.Lstat(file); errors.Is(err, fs.ErrNotExist) && len(named) == 0 {
			continue
		}
		most := int64(maxInbandFile)
		if t == inband.SysDevices {
			most = maxDevices
		}
		data, err := readRegular(root, file, most)
		if err != nil {
			return nil, 0, exit.Usagef("the input's file of %s is missing, unreadable or too large", t)
		}
		files = append(files, inbandFile{t, data})
		read[strings.Split(filepath.Clean(file), string(filepath.Separator))[0]] = true
	}
	dir, err := root.Open(".")
	if err != nil {
		return nil, 0, errInput
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil, 0, errInput
	}
	for _, n := range names {
		if !read[n] {
			ignored++
		}
	}
	return files, ignored, nil
}

// onlyInband refuses a directory of in-band output that holds anything else, which nothing would scan, and one that holds a
// marker: it is raw, or the run that wrote it had findings, of which a scan with no denylist may see none.
func onlyInband(path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return errInput
	}
	marked := false
	for _, e := range entries {
		if n := e.Name(); n == marker.Name {
			marked = true
		} else if !slices.Contains(inbandNames(), n) {
			return exit.Usagef("--in holds %q, which is no tool's file and is not scanned: remove it", n)
		}
	}
	if marked {
		return &exit.Error{Kind: exit.Findings, Err: errors.New("--in still holds the marker " + marker.Name +
			": it is raw, or the run that wrote it had findings, which its report lists. Sanitize again until a run has none")}
	}
	return nil
}

// placeholders says whether a value stands for none, by the rule set.
func placeholders(set *rules.Set) func(string) bool {
	return func(v string) bool { return set.Skip(identity.UUID, v) }
}

// inband collects the originals of the files.
func (c *collector) inband(ctx context.Context, files []inbandFile) error {
	from := &inband.Collector{Placeholder: placeholders(c.set)}
	for _, f := range files {
		if err := stopped(ctx); err != nil {
			return err
		}
		if err := from.Add(f.tool, f.data); err != nil {
			return exit.Usagef("the input's file of %s %w", f.tool, err)
		}
	}
	for _, o := range from.Originals() {
		if err := c.add(o); err != nil {
			return exit.Usagef("the input holds too many identifiers")
		}
	}
	return nil
}

// writeInband writes each file to dir under its tool's name, and tells of what no reader knew.
func (j *job) writeInband(dir string) ([]inbandFile, error) {
	w, err := inband.NewWriter(j.c.list, j.plan.drawn, placeholders(j.set))
	if err != nil {
		return nil, err
	}
	var out []inbandFile
	for _, f := range j.inband {
		if err := stopped(j.ctx); err != nil {
			return nil, err
		}
		r, err := w.Write(f.tool, f.data)
		if err != nil {
			return nil, err
		}
		if err := atrest.WriteFile(filepath.Join(dir, string(f.tool)), r.Data); err != nil {
			return nil, err
		}
		j.written.redacted += r.Redacted
		lost := notUnderstood{file: string(f.tool), bytes: r.UnreadBytes, size: len(f.data)}
		for _, u := range r.Unread {
			j.unread = append(j.unread, unreadText{string(f.tool), u.Place, u.Shape, u.Length, u.Count})
			lost.values += u.Count
		}
		j.lost = append(j.lost, lost)
		for _, k := range r.Kept {
			j.passed = append(j.passed, passedText{string(f.tool), k.Field, k.Text, k.Length, k.Count})
		}
		line := 0
		for text := range strings.Lines(string(r.Data)) {
			j.plan.dates(j.written, placeRef{file: string(f.tool), path: []string{at(line)}}, "", text, nil, false)
			line++
		}
		out = append(out, inbandFile{f.tool, r.Data})
	}
	return out, nil
}

// scanInband is the residual scan of the files written.
func scanInband(ctx context.Context, files []inbandFile, set *rules.Set, opts scanOptions) (*scanResult, error) {
	s, err := newScanner(opts)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if err := stopped(ctx); err != nil {
			return nil, err
		}
		name := string(f.tool)
		found, err := inband.Check(f.tool, f.data, placeholders(set))
		if err != nil {
			return nil, err
		}
		for _, x := range found {
			context := fmt.Sprintf("%d bytes of the shape %s", x.Length, strconv.Quote(x.Shape))
			if err := s.add(name, []string{at(x.Line)}, nil, x.Offset, x.Length, x.Matcher, kindScan, context); err != nil {
				return nil, err
			}
		}
		line := 0
		for text := range strings.Lines(string(f.data)) {
			place := where{file: name, path: []string{at(line)}}
			if err := s.markedMACs(place, text); err != nil {
				return nil, err
			}
			if s.deny != nil {
				if err := s.text(place, strings.TrimSuffix(text, "\n"), textOpts{bare: true}); err != nil {
					return nil, err
				}
			}
			line++
		}
	}
	return s.done()
}

// markedMACs records the MAC addresses of a line of in-band output that have the form of a pseudonym, which package inband
// takes for one, and are none that the run is known to have written. Twelve digits with nothing between them may be an address
// of memory.
func (s *scanner) markedMACs(w where, line string) error {
	if !strings.Contains(line, "5a") && !strings.Contains(line, "5A") { // the lines of a listing are millions
		return nil
	}
	for _, m := range scan.Raw(line, false) {
		if m.Matcher != scan.MAC || len(m.Text) == 12 || !identity.MAC.Drawn(m.Text) ||
			s.pseudonym(identity.MAC, hwid.Hex(m.Text)) {
			continue
		}
		kind := kindScan
		if s.unproved(m) {
			kind = kindUnproved
		}
		if err := s.add(w.file, w.path, w.index, m.At, len(m.Text), m.Matcher, kind, hidden); err != nil {
			return err
		}
	}
	return nil
}
