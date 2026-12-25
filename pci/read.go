// SPDX-License-Identifier: BSD-3-Clause

// Package pci is a server's PCI functions as its operating system sees them: a model that keeps what a source did not say
// apart from what it said is none, readers of the listings that tools make of them, and the tree that the functions form.
//
// Read reads one listing, whatever its form. Join makes one set of functions of all the listings of a machine. Another form
// is another reader that gives a Listing. What names one unit, as a serial number, has no place in the model, and no reader
// takes it.
package pci

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"regexp"
	"strings"
)

// The refusals of a listing. None quotes it.
var (
	ErrRead      = errors.New("cannot be read")
	ErrForm      = errors.New("is no listing of a form that is read")
	ErrMalformed = errors.New("is not in the listing's form")
	ErrNumbers   = errors.New("names a class or a device without its number: list with lspci -nn")
	ErrDetail    = errors.New("is a function with no details below it: list with lspci -vv")
	ErrTooLarge  = errors.New("is over the size limit")
)

// The bounds on one listing: its bytes, those of one line, and its functions.
var maxBytes, maxLine, maxFunctions = 64 << 20, 64 << 10, 16 << 10

// Form is a form of listing.
type Form string

const (
	// FormFunctions is a line for each function: its address, then vendor=, device=, class=, numa= and root=, as sysfs has them.
	FormFunctions Form = "functions"
	// FormPaths is the path of each function below /sys/devices, one to a line, or all that find prints of that directory.
	FormPaths Form = "paths"
	// FormLSPCI is the output of lspci -nn -vv, or with more v.
	FormLSPCI Form = "lspci"
)

// Forms are the forms that Read knows.
var Forms = []Form{FormFunctions, FormPaths, FormLSPCI}

// Listing is what one listing says.
type Listing struct {
	Form Form
	// SHA256 is the digest of its bytes, in hexadecimal.
	SHA256    string
	Functions []Function
}

// lineReader takes the lines of a listing that are not blank, one by one, and then their end.
type lineReader interface {
	line(text string) error
	end() ([]Function, error)
}

// Read reads one listing, whose form its first line tells. An error names the line and never quotes it.
func Read(r io.Reader) (*Listing, error) {
	sum := sha256.New()
	in := &capped{r: r, left: maxBytes, sum: sum}
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, maxLine)
	var form Form
	var reader lineReader
	n := 0
	for lines.Scan() {
		n++
		text := lines.Text()
		if strings.TrimSpace(text) == "" {
			continue
		}
		if reader == nil {
			if form, reader = readerOf(text); reader == nil {
				return nil, at(n, ErrForm)
			}
		}
		if err := reader.line(text); err != nil {
			return nil, at(n, err)
		}
	}
	switch err := lines.Err(); {
	case errors.Is(err, bufio.ErrTooLong), errors.Is(err, ErrTooLarge):
		return nil, at(n+1, ErrTooLarge)
	case err != nil:
		return nil, at(n+1, ErrRead)
	case reader == nil:
		return nil, at(n+1, ErrForm)
	}
	fs, err := reader.end()
	if err != nil {
		return nil, at(n, err)
	}
	return &Listing{Form: form, SHA256: hex.EncodeToString(sum.Sum(nil)), Functions: fs}, nil
}

func at(line int, err error) error { return fmt.Errorf("line %d %w", line, err) }

// readerOf is the form of the listing that begins with text, and its reader.
func readerOf(text string) (Form, lineReader) {
	switch {
	case strings.HasPrefix(text, "/"):
		return FormPaths, &pathReader{}
	case functionStart.MatchString(text):
		return FormFunctions, &functionReader{}
	case lspciStart.MatchString(text):
		return FormLSPCI, &lspciReader{}
	}
	return "", nil
}

// capped reads at most left bytes and refuses one more, and sums what it reads.
type capped struct {
	r    io.Reader
	left int
	sum  hash.Hash
}

func (c *capped) Read(p []byte) (int, error) {
	n, err := c.r.Read(p[:min(len(p), c.left+1)])
	if c.left -= n; c.left < 0 {
		return 0, ErrTooLarge
	}
	c.sum.Write(p[:n])
	return n, err
}

// table is the functions a reader has met, each once.
type table struct {
	at map[Address]int
	fs []Function
}

// add adds a function that the listing has not given yet.
func (t *table) add(f Function) (*Function, error) {
	if _, ok := t.at[f.Address]; ok {
		return nil, ErrTwice
	}
	if len(t.fs) == maxFunctions {
		return nil, ErrTooLarge
	}
	if t.at == nil {
		t.at = map[Address]int{}
	}
	t.at[f.Address] = len(t.fs)
	t.fs = append(t.fs, f)
	return &t.fs[len(t.fs)-1], nil
}

func (t *table) end() ([]Function, error) { return t.fs, nil }

// text reads a value in its form, or is nil.
func text[T any, P interface {
	*T
	UnmarshalText(text []byte) error
}](s string) *T {
	v := new(T)
	if P(v).UnmarshalText([]byte(s)) != nil {
		return nil
	}
	return v
}

var functionStart = regexp.MustCompile(`^` + addressForm + ` vendor=`)

// functionReader reads FormFunctions. A key it does not know is passed over, as driver=, which is the running system's.
type functionReader struct{ table }

func (r *functionReader) line(line string) error {
	words := strings.Split(line, " ")
	address := text[Address](words[0])
	if address == nil {
		return ErrMalformed
	}
	f := Function{Address: *address}
	given := map[string]string{}
	for _, w := range words[1:] {
		key, value, ok := strings.Cut(w, "=")
		if _, twice := given[key]; !ok || twice {
			return ErrMalformed
		}
		given[key] = value
	}
	hex := func(key string) string {
		digits, ok := strings.CutPrefix(given[key], "0x")
		if !ok {
			return ""
		}
		return digits
	}
	f.ID, f.Class = text[ID](hex("vendor")+":"+hex("device")), text[Class](hex("class"))
	if f.ID == nil || f.Class == nil {
		return ErrMalformed
	}
	if value := given["numa"]; value != "" { // empty where the kernel tells of no node
		if f.NUMA = node(value); f.NUMA == nil {
			return ErrMalformed
		}
	}
	if value, ok := given["root"]; ok {
		if f.Root = rootOf(value); f.Root == nil {
			return ErrMalformed
		}
	}
	_, err := r.add(f)
	return err
}

// node is a NUMA node as the kernel writes it, -1 for none, or nil.
func node(s string) *Node {
	if none := NoNode; s == "-1" {
		return &none
	}
	n := text[Node](s)
	if n == nil || *n == NoNode {
		return nil
	}
	return n
}

// rootOf is the bus of a root as sysfs names its directory, pci0000:00, or nil.
func rootOf(s string) *Bus {
	name, ok := strings.CutPrefix(s, "pci")
	if !ok {
		return nil
	}
	return text[Bus](name)
}

// pathReader reads FormPaths. A path names each bridge above its function too, and the last root in it is the function's: a
// function that opens a domain of its own has that domain's root below it. What find prints of all of /sys/devices is read
// too: a path ends at what a function holds, and one of no function says nothing.
type pathReader struct{ table }

// nearAddress is a name that begins as an address does. What the kernel names so below a function is a service of a port,
// which goes on after a colon.
var nearAddress = regexp.MustCompile(`^[0-9a-f]{4,8}:[0-9a-f]{2}:[^:]*$`)

// redactedLine is what sanitizing left of a line that is no path, as of a message of find's own.
var redactedLine = regexp.MustCompile(`^<redacted:[0-9]+>$`)

func (r *pathReader) line(line string) error {
	if redactedLine.MatchString(line) {
		return nil
	}
	if !strings.HasPrefix(line, "/") {
		return ErrMalformed
	}
	var root *Bus
	var above *Address
	for _, name := range strings.Split(line, "/") {
		if b := rootOf(name); b != nil {
			root, above = b, nil
			continue
		}
		a := text[Address](name)
		switch {
		case a == nil && root != nil:
			if nearAddress.MatchString(name) {
				return ErrMalformed
			}
			return nil // what a function or a root holds
		case a == nil:
			continue // what a root is below, as a platform's device
		case root == nil:
			return ErrMalformed
		}
		f := Function{Address: *a, Parent: above}
		if above == nil {
			f.Root = root
		}
		if i, ok := r.at[*a]; ok {
			if !same(&r.fs[i].Parent, f.Parent) || !same(&r.fs[i].Root, f.Root) {
				return ErrDiffer
			}
		} else if _, err := r.add(f); err != nil {
			return err
		}
		above = a
	}
	return nil
}

func (r *pathReader) end() ([]Function, error) {
	if len(r.fs) == 0 {
		return nil, ErrForm
	}
	return r.fs, nil
}
