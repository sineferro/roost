// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/sineferro/roost/format/capdir"
	unsanitized "github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/yamlfile"
)

// maxCaptures bounds the entries of the sanitized captures a check looks through.
const maxCaptures = 4096

// stampNotices tells in one line how many of the roost's sanitized captures have neither the marker nor the sanitizer's stamp.
// A capture with the marker, or whose capture.json does not read, is refused by what reads it, and is not counted.
func (r *Roost) stampNotices() []string {
	d, err := r.root.Open(SanitizedDir)
	if err != nil {
		return nil // a roost need hold none
	}
	es, err := yamlfile.Entries(d, maxCaptures)
	d.Close()
	if err != nil {
		return []string{SanitizedDir + " was not looked through for captures with no stamp of the sanitizer's"}
	}
	n := 0
	for _, e := range es {
		if e.IsDir() && r.unstamped(e.Name()) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%s: captures with no stamp of the sanitizer's: %d. A build before the stamp sanitized them, or "+
		"they are raw and lost their marker. Unless you know that they were sanitized, sanitize them again from the raw "+
		"captures before you share them; roost capture verify tells which they are", SanitizedDir, n)}
}

func (r *Roost) unstamped(name string) bool {
	root, err := r.root.OpenRoot(SanitizedDir + "/" + name)
	if err != nil {
		return false
	}
	defer root.Close()
	if _, err := root.Lstat(unsanitized.Name); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	c, err := capdir.ReadCapture(root)
	return err == nil && c.Sanitized == nil
}
