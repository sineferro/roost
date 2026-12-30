// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/capdir"
	unsanitized "github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// maxCaptures bounds the entries of the sanitized captures a check looks through.
const maxCaptures = 4096

// captureNotices are what the roost's sanitized captures are told for: each that carries the marker of raw output or whose
// capture.json does not read, by its name; in one line, how many have neither the marker nor the sanitizer's stamp; and for
// each set of trees, in one line, the captures it lists that the roost does not hold.
func (r *Roost) captureNotices(names []string, trees map[string]*loaded) (notices []string) {
	var es []fs.DirEntry
	d, err := r.root.Open(SanitizedDir)
	if err == nil {
		es, err = yamlfile.Entries(d, maxCaptures)
		d.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return []string{SanitizedDir + " was not looked through for captures with no stamp of the sanitizer's"}
	}
	held, unstamped := map[string]bool{}, 0
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		held[e.Name()] = true
		at := SanitizedDir + "/" + e.Name()
		if !naming.Valid(e.Name()) {
			at = "a capture in " + SanitizedDir + " whose name is none"
		}
		switch r.stateOf(e.Name()) {
		case isMarked:
			notices = append(notices, at+" carries the marker "+unsanitized.Name+", so it is raw: sanitize it, and do not "+
				"share it as it is")
		case isUnread:
			notices = append(notices, at+": its capture.json does not read, so nothing says that it is sanitized")
		case isUnstamped:
			unstamped++
		}
	}
	if unstamped > 0 {
		notices = append(notices, fmt.Sprintf("%s: captures with no stamp of the sanitizer's: %d. A build before the stamp "+
			"sanitized them, or they are raw and lost their marker. Unless you know that they were sanitized, sanitize them "+
			"again from the raw captures before you share them; roost capture verify tells which they are",
			SanitizedDir, unstamped))
	}
	for _, name := range names {
		told := map[string]bool{}
		for _, p := range trees[name].platforms {
			for _, c := range slices.Sorted(maps.Keys(p.Sets)) {
				set := p.Sets[c]
				if told[set.CaptureSet] {
					continue
				}
				told[set.CaptureSet] = true
				var gone []string
				for i, listed := range set.Captures {
					if listed.Sanitized != "" && !held[listed.Sanitized] {
						gone = append(gone, fmt.Sprintf("/captures/%d", i))
					}
				}
				if gone != nil {
					notices = append(notices, fmt.Sprintf("%s/%s/controllers/%s.yaml lists what is not in %s: %s",
						platforms, name, set.CaptureSet, SanitizedDir, strings.Join(gone, ", ")))
				}
			}
		}
	}
	return notices
}

// stamp is what a capture directory says of itself: that it is raw, nothing that reads, or whether the sanitizer wrote it.
type stamp int

const (
	isStamped stamp = iota
	isUnstamped
	isMarked
	isUnread
)

// stateOf is what the capture name says of itself. A directory with no capture.json is no capture of Redfish, and says nothing.
func (r *Roost) stateOf(name string) stamp {
	root, err := r.root.OpenRoot(SanitizedDir + "/" + name)
	if err != nil {
		return isUnread
	}
	defer root.Close()
	if _, err := root.Lstat(unsanitized.Name); !errors.Is(err, fs.ErrNotExist) {
		return isMarked
	}
	switch c, err := capdir.ReadCapture(root); {
	case errors.Is(err, fs.ErrNotExist) || err == nil && c.Sanitized != nil:
		return isStamped
	case err != nil:
		return isUnread
	}
	return isUnstamped
}
