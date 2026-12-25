// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/program/exit"
)

var errInput = errors.New("an input is missing, unreadable or not as required")

// resolve is p as the kernel would reach it: the part that exists with its links followed, the rest joined on.
func resolve(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	for cur := abs; ; {
		r, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(r, rest), nil
		}
		if _, lerr := os.Lstat(cur); lerr == nil {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		rest, cur = filepath.Join(filepath.Base(cur), rest), parent
	}
}

func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// The refusals of a key file, each naming what is required of it.
var (
	errKeyAbsent = errors.New("the key file is not there")
	errKeyRead   = errors.New("the key file cannot be read")
	errKeyFile   = errors.New("the key file is not a regular file")
	errKeyMode   = errors.New("the key file is open to others than its owner: chmod 600 it")
	errKeySize   = errors.New("the key file is not of 32 bytes")
	errKeyTree   = errors.New("the key file is inside a git work tree")
)

// readKey reads the key file: a regular file, not a link, private to its owner, of exactly 32 bytes, outside any
// git work tree.
func readKey(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errKeyAbsent
	case err != nil:
		return nil, errKeyRead
	case !info.Mode().IsRegular():
		return nil, errKeyFile
	case info.Mode().Perm()&0o077 != 0:
		return nil, errKeyMode
	case info.Size() != 32:
		return nil, errKeySize
	}
	real, err := resolve(path)
	if err != nil {
		return nil, errKeyRead
	}
	if atrest.WorkTree(filepath.Dir(real)) != "" {
		return nil, errKeyTree
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errKeyRead
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(opened, info) {
		return nil, errKeyRead
	}
	key, err := io.ReadAll(io.LimitReader(f, 33))
	if err != nil {
		return nil, errKeyRead
	}
	if len(key) != 32 {
		return nil, errKeySize
	}
	return key, nil
}

// input is the input a run names, read: where it is, what form it is in, the options that shape the run, and the
// identity map it carries in.
type input struct {
	options
	abs, resolved string
	form          form
	carried       []mapLine
}

// options are the key, the rule set and the lists a run reads before anything else of its own.
type options struct {
	key     []byte
	set     *rules.Set
	deny    []string
	waivers []Waiver
}

// newKey is the key of a run given none: fresh, never written, so its pseudonyms agree within the run and cannot be
// matched, or confirmed against guessed originals, afterwards.
func newKey() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand.Read never returns an error
	drewKey(key)
	return key
}

func readOptions(s *settings) (*options, error) {
	var key []byte
	if s.Key == "" {
		key = newKey()
	} else {
		var err error
		if key, err = readKey(s.Key); err != nil {
			return nil, exit.Usagef("%w", err)
		}
	}
	set, err := ruleSet(s.Rules, s.Roost)
	if err != nil {
		return nil, err
	}
	deny, waivers, err := lists(s.Denylist, s.Waivers)
	if err != nil {
		return nil, err
	}
	return &options{key: key, set: set, deny: deny, waivers: waivers}, nil
}

// readCarried reads the identity map --map-in names, if any, made with the key.
func readCarried(s *settings, key []byte) ([]mapLine, error) {
	if s.MapIn == "" {
		return nil, nil
	}
	carried, err := readMap(s.MapIn, key)
	switch {
	case errors.Is(err, errMapVersion), errors.Is(err, errMapScheme), errors.Is(err, errMapKey):
		return nil, exit.Usagef("%v", err)
	case err != nil:
		return nil, exit.Usagef("the identity map is not usable")
	}
	return carried, nil
}

// readInput resolves --in, detects its form and reads the options, unless the caller has them, and the identity map.
func readInput(s *settings, o *options) (*input, error) {
	abs, err := filepath.Abs(s.in)
	if err != nil {
		return nil, exit.Usagef("--in is not usable")
	}
	inR, err := resolve(s.in)
	if err != nil {
		return nil, exit.Usagef("--in is not usable")
	}
	if o == nil {
		if o, err = readOptions(s); err != nil {
			return nil, err
		}
	}
	frm := formInband // what --tools says it is, whatever its files are called
	if len(s.Tools) == 0 {
		frm, err = detect(inR)
	} else if info, serr := os.Stat(inR); serr != nil || !info.IsDir() {
		err = errInput
	}
	if err != nil {
		return nil, exit.Usagef("--in is no capture directory, IPMI directory or directory of in-band output")
	}
	if frm == formInband && (s.Trace != "" || s.Metrics != "") {
		return nil, exit.Usagef("--trace and --metrics are of a capture, and not of in-band output")
	}
	carried, err := readCarried(s, o.key)
	if err != nil {
		return nil, err
	}
	return &input{options: *o, abs: abs, resolved: inR, form: frm, carried: carried}, nil
}

var formatNames = map[string]bool{"UNSANITIZED": true, "capture.json": true, "requests.jsonl": true, "links.jsonl": true,
	"probes.jsonl": true, "volatile.json": true, "bodies": true}

// errLostLines is the refusal of a complete capture whose other files tell of requests past the last that requests.jsonl has:
// what the lost lines said, and the bodies they named, would be missing from an output that calls itself complete.
var errLostLines = errors.New("requests.jsonl ends before the capture does")

// countIgnored counts the entries of the input the output will not carry: those outside the format, and body
// files no request names. One of those numbered past the last request of a complete capture is errLostLines, as is a probe
// that says it was sent past it.
func countIgnored(root *os.Root, d *capdir.Dir) (int, error) {
	last := 0
	if n := len(d.Requests); n > 0 {
		last = d.Requests[n-1].Seq
	}
	lost := func(seq int) bool { return seq > last && d.Capture.Stop == capdir.StopComplete }
	for _, p := range d.Probes {
		if p.Seq != nil && lost(*p.Seq) {
			return 0, errLostLines
		}
	}
	named := map[string]bool{}
	for _, r := range d.Requests {
		if r.Body != nil {
			named[r.Body.File] = true
		}
	}
	n := 0
	count := func(sub string, ok func(string) bool) error {
		f, err := root.Open(sub)
		if err != nil {
			return err
		}
		defer f.Close()
		for {
			entries, err := f.ReadDir(256)
			for _, e := range entries {
				if !ok(e.Name()) {
					n++
				}
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	if err := count(".", func(name string) bool { return formatNames[name] }); err != nil {
		return 0, errInput
	}
	past := false
	if err := count("bodies", func(name string) bool {
		number, _, _ := strings.Cut(name, ".")
		seq, err := strconv.Atoi(number)
		past = past || err == nil && lost(seq)
		return named["bodies/"+name]
	}); err != nil {
		return 0, errInput
	}
	if past {
		return 0, errLostLines
	}
	return n, nil
}
