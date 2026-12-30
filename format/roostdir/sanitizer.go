// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"embed"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/yamlfile"
)

// maxRuleFiles is the most rule files the sanitizer directory holds, its dotfiles aside.
const maxRuleFiles = 64

// Sanitizer is the roost's directory of sanitizer rule files, <name>.yaml each; one the roost does not have holds none. It
// is opened when asked for, not by Open, so only what reads rule files can be refused for it. A file whose name is no rule
// file's, a link, a subdirectory and anything else that is not a regular file is refused, and so are more than 64 rule
// files; a dotfile is skipped, and not counted.
func (r *Roost) Sanitizer() (fs.FS, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sanitizer == nil {
		switch ok, err := kind(r.root, sanitizer, sanitizer); {
		case err != nil:
			return nil, err
		case !ok:
			return noRuleFiles{}, nil
		}
		dir, err := r.root.OpenRoot(sanitizer)
		if err != nil {
			return nil, refused(sanitizer, yamlfile.ErrRead)
		}
		if err := ruleFiles(dir); err != nil {
			dir.Close()
			return nil, err
		}
		r.sanitizer = dir
	}
	return r.sanitizer.FS(), nil
}

// noRuleFiles is the sanitizer directory a roost does not have: the empty directory, which has no file to stat.
type noRuleFiles struct{ embed.FS }

func (noRuleFiles) Stat(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }

// ruleFiles holds the sanitizer directory dir to its layout, naming an entry that is outside it when the name is plain.
func ruleFiles(dir *os.Root) error {
	d, err := dir.Open(".")
	if err != nil {
		return refused(sanitizer, yamlfile.ErrRead)
	}
	defer d.Close()
	es, err := listing(d, sanitizer, maxRuleFiles)
	if err != nil {
		return err
	}
	for _, e := range es {
		if name, yaml := strings.CutSuffix(e.Name(), ".yaml"); !yaml || !e.Type().IsRegular() || !naming.ValidSanitizer(name) {
			label := sanitizer
			if naming.Valid(e.Name()) {
				label += "/" + e.Name()
			}
			return refused(label, errStray)
		}
	}
	return nil
}

// checkRuleFiles reads every rule file of the sanitizer directory as a roost's, each with base alone, so that one with a
// rule base also gives is noticed, and returns the notices; and holds each family to name only files that the roost or
// the binary has, which load together over base as a capture of the family applies them.
func (r *Roost) checkRuleFiles(table profile.Table) (notices []string, err error) {
	fsys, err := r.Sanitizer()
	if err != nil {
		return nil, err
	}
	base, err := rules.Embedded("base")
	if err != nil {
		return nil, refused(sanitizer, err)
	}
	es, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, refused(sanitizer, yamlfile.ErrRead)
	}
	held := map[string]rules.File{}
	for _, e := range es {
		name, yaml := strings.CutSuffix(e.Name(), ".yaml")
		if !yaml || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		f, err := rules.Read(fsys, name)
		var s *rules.Set
		if err == nil {
			s, err = rules.New(base, f)
		}
		if err != nil {
			return nil, refused(sanitizer, err)
		}
		if len(s.Covered()) > 0 {
			notices = append(notices, sanitizer+"/"+name+".yaml holds a rule that base also gives")
		}
		held[name] = f
	}
	for _, fam := range slices.Sorted(maps.Keys(table.Rules)) {
		set := []rules.File{base}
		for _, n := range table.Rules[fam].Sanitizer {
			f, ok := held[n]
			if !ok {
				if f, err = rules.Embedded(n); err != nil {
					return nil, refused(families+"/"+fam+".yaml", ErrNoRuleFile)
				}
			}
			set = append(set, f)
		}
		if _, err := rules.New(set...); err != nil {
			return nil, refused(families+"/"+fam+".yaml", err)
		}
	}
	return notices, nil
}
