// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/yamlfile"
)

func refusal(kind exit.Kind, msg string) error {
	return &exit.Error{Kind: kind, Err: errors.New(msg)}
}

// ruleSet is base and the rule files named. A file is one embedded in the binary or one in the sanitizer
// directory of the roost at roostPath, never both; the roost is opened only when a file is named.
func ruleSet(names []string, roostPath string) (*rules.Set, error) {
	base, err := rules.Embedded("base")
	if err != nil {
		return nil, refusal(exit.Internal, "internal error")
	}
	files := []rules.File{base}
	if len(names) > 0 {
		named, err := namedFiles(names, roostPath)
		if err != nil {
			return nil, err
		}
		files = append(files, named...)
	}
	set, err := rules.New(files...)
	if err != nil {
		return nil, exit.Usagef("rule file %s is refused", culprit(files))
	}
	return set, nil
}

// culprit is the name of the file that keeps files from loading together. A file is refused for itself and the files
// before it alone, so the shortest run of files that does not load ends with it.
func culprit(files []rules.File) string {
	for i := range files {
		if _, err := rules.New(files[:i+1]...); err != nil {
			return files[i].Name
		}
	}
	return files[len(files)-1].Name
}

func namedFiles(names []string, roostPath string) ([]rules.File, error) {
	var held fs.FS
	if roostPath != "" {
		r, _, err := openRoost(roostPath)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		if held, err = r.Sanitizer(); err != nil {
			return nil, exit.Usagef("the roost's sanitizer directory is refused")
		}
	}
	names = slices.Clone(names)
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}
	var files []rules.File
	for i, n := range names {
		switch {
		case !naming.ValidSanitizer(n):
			return nil, exit.Usagef("a rule file is unknown")
		case n == "base":
			return nil, exit.Usagef("rule file base is always applied and cannot be named")
		case slices.Contains(names[:i], n):
			return nil, exit.Usagef("rule file %s is named twice", n)
		}
		f, err := resolveFile(n, held)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// resolveFile is the rule file name, from the binary or from held, the roost's sanitizer directory if it has one.
func resolveFile(name string, held fs.FS) (rules.File, error) {
	emb, errEmb := rules.Embedded(name)
	var rf rules.File
	errRoost := yamlfile.ErrMissing
	if held != nil {
		rf, errRoost = rules.Read(held, name)
	}
	embMissing, roostMissing := errors.Is(errEmb, yamlfile.ErrMissing), errors.Is(errRoost, yamlfile.ErrMissing)
	switch {
	case embMissing && roostMissing:
		return rules.File{}, exit.Usagef("rule file %s is unknown", name)
	case !embMissing && !roostMissing:
		return rules.File{}, exit.Usagef("rule file %s is in the binary and in the roost", name)
	case embMissing && errRoost != nil, !embMissing && errEmb != nil:
		return rules.File{}, exit.Usagef("rule file %s is refused", name)
	case embMissing:
		return rf, nil
	}
	return emb, nil
}

// lists reads the denylist and the waivers, when given.
func lists(denylist, waiverFile string) (deny []string, waivers []Waiver, err error) {
	if deny, err = list(denylist, "denylist", ParseDenylist); err != nil {
		return nil, nil, err
	}
	waivers, err = list(waiverFile, "waiver file", ParseWaivers)
	return deny, waivers, err
}

func list[T any](path, what string, parse func([]byte) ([]T, error)) ([]T, error) {
	if path == "" {
		return nil, nil
	}
	data, err := atrest.ReadFile(path, maxList)
	if err != nil {
		return nil, exit.Usagef("the %s cannot be read", what)
	}
	out, err := parse(data)
	if errors.Is(err, errWaiversVersion) {
		return nil, exit.Usagef("%v", err)
	}
	if err != nil {
		return nil, exit.Usagef("the %s is not as required", what)
	}
	return out, nil
}
