// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/yamlfile"
)

// The refusals of a tool's sources, each naming the file or the directory and quoting nothing of it.
var (
	ErrToolSource = errors.New("is a tool source directory outside its limits, or holding a link or a special file")
	ErrToolOrphan = errors.New("is a tool source directory no tool names")
	ErrNoSource   = errors.New("names a source directory the roost does not have")
)

// tools is the layout's directory of tools: <name>.yaml each, and the sources of a tool in <name>/.
const tools = "tools"

// The limits on a roost's tools: the files, and the bytes of them all; and on the source directory of one, its entries
// (files and directories), the bytes of its files and the levels of directories below it.
var (
	maxTools, maxToolTotal                            = 64, 1 << 20
	maxSourceEntries, maxSourceBytes, maxSourceLevels = 8192, 64 << 20, 32
)

// Tool is the tool named name, read from its file.
func (r *Roost) Tool(name string) (*toolfile.Tool, error) {
	if !naming.ValidShort(name) {
		return nil, refused(tools, yamlfile.ErrMissing)
	}
	if _, err := kind(r.root, tools, tools); err != nil {
		return nil, err
	}
	return one(r, tools, name, toolfile.MaxBytes, toolfile.Read)
}

// EachTool reads the roost's tools one at a time, in name order, giving each to f, which may keep it or let it go. Their
// files share the directory's limits, and their nodes the roost-wide budget. A roost with no tools directory has none;
// dotfiles are not read. A source directory that no build copies is refused here as by a check, once f has had every tool.
func (r *Roost) EachTool(f func(name string, t *toolfile.Tool) error) error {
	files, dirs, err := r.toolLayout()
	if err != nil || len(files)+len(dirs) == 0 {
		return err
	}
	d, err := r.root.OpenRoot(tools)
	if err != nil {
		return refused(tools, yamlfile.ErrRead)
	}
	defer d.Close()
	names := make([]string, len(files))
	for i, n := range files {
		names[i] = n + ".yaml"
	}
	copied := map[string]bool{}
	if err := eachFile(d, tools, names, maxTools, toolfile.MaxBytes, maxToolTotal, nodeReader(maxRoostNodes),
		toolfile.ReadWithin, func(name string, t *toolfile.Tool) error {
			copied[sourceOf(name, t)] = true
			return f(name, t)
		}); err != nil {
		return err
	}
	for _, dir := range dirs {
		if !copied[dir] {
			return refused(tools+"/"+dir, ErrToolOrphan)
		}
	}
	return nil
}

// sourceOf is the directory under tools/ that the build of the tool called name copies where it is there: the one its src
// names, else the one of its own name. It is "" for a prebuilt tool, which has none.
func sourceOf(name string, t *toolfile.Tool) string {
	switch {
	case t.Build == nil:
		return ""
	case t.Build.Src != "":
		return t.Build.Src
	}
	return name
}

// toolLayout lists the directory of tools: the names of its tool files, and of its source directories, each sorted and
// without its extension. Anything else but a dotfile is refused.
func (r *Roost) toolLayout() (files, dirs []string, err error) {
	switch ok, err := kind(r.root, tools, tools); {
	case err != nil:
		return nil, nil, err
	case !ok:
		return nil, nil, nil
	}
	d, err := r.root.Open(tools)
	if err != nil {
		return nil, nil, refused(tools, yamlfile.ErrRead)
	}
	defer d.Close()
	es, err := listing(d, tools, 2*maxTools)
	if errors.Is(err, ErrTooMany) {
		err = tooMany(tools, maxTools)
	}
	if err != nil {
		return nil, nil, err
	}
	for _, e := range es {
		stem, yaml := strings.CutSuffix(e.Name(), ".yaml")
		switch {
		case e.Type().IsRegular() && yaml && naming.ValidShort(stem):
			files = append(files, stem)
		case e.IsDir() && naming.ValidShort(e.Name()):
			dirs = append(dirs, e.Name())
		default:
			return nil, nil, refused(tools, errStray)
		}
	}
	if len(files) > maxTools || len(dirs) > maxTools {
		return nil, nil, tooMany(tools, maxTools)
	}
	slices.Sort(files) // the listing's order is of whole names, where a.b.yaml is before a.yaml
	return files, dirs, nil
}

// ToolSource is the directory under tools/ that the build of the tool called name copies as its sources: the one its
// src names, which must be there, else the one of its own name where it has one, else none, as is a prebuilt tool's.
func (r *Roost) ToolSource(name string, t *toolfile.Tool) (string, error) {
	dir := sourceOf(name, t)
	if dir == "" {
		return "", nil
	}
	fi, err := r.root.Lstat(tools + "/" + dir)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && !fi.IsDir():
		if t.Build.Src != "" {
			return "", refused(tools+"/"+name+".yaml", ErrNoSource)
		}
		return "", nil
	case err != nil:
		return "", refused(tools+"/"+name+".yaml", yamlfile.ErrRead)
	}
	return dir, nil
}

// checkTools reads every tool and holds it to the roost: the source directory it names is there, every source directory
// is one a build copies, and each is within its limits and holds nothing but files and directories.
func (r *Roost) checkTools() (map[string]*toolfile.Tool, error) {
	_, dirs, err := r.toolLayout()
	if err != nil {
		return nil, err
	}
	held := map[string]*toolfile.Tool{}
	err = r.EachTool(func(name string, t *toolfile.Tool) error {
		held[name] = t
		_, err := r.ToolSource(name, t)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if err := r.walkSource(dir); err != nil {
			return nil, err
		}
	}
	return held, nil
}

// walkSource holds the source directory tools/dir to its limits, reading nothing of its files: its entries, the bytes of
// its files and its levels, and only files and directories in it.
func (r *Roost) walkSource(dir string) error {
	label := tools + "/" + dir
	top, err := r.root.OpenRoot(label)
	if err != nil {
		return refused(label, yamlfile.ErrRead)
	}
	defer top.Close()
	left, size := maxSourceEntries, int64(maxSourceBytes)
	var walk func(in *os.Root, level int) error
	walk = func(in *os.Root, level int) error {
		d, err := in.Open(".")
		if err != nil {
			return refused(label, yamlfile.ErrRead)
		}
		defer d.Close()
		es, err := yamlfile.AllEntries(d, left)
		switch {
		case errors.Is(err, yamlfile.ErrEntries):
			return refused(label, ErrToolSource)
		case err != nil:
			return refused(label, yamlfile.ErrRead)
		}
		left -= len(es)
		for _, e := range es {
			switch {
			case e.IsDir():
				if level+1 > maxSourceLevels {
					return refused(label, ErrToolSource)
				}
				sub, err := in.OpenRoot(e.Name())
				if err != nil {
					return refused(label, yamlfile.ErrRead)
				}
				err = walk(sub, level+1)
				sub.Close()
				if err != nil {
					return err
				}
			case e.Type().IsRegular():
				fi, err := e.Info()
				if err != nil {
					return refused(label, yamlfile.ErrRead)
				}
				if size -= fi.Size(); size < 0 {
					return refused(label, ErrToolSource)
				}
			default:
				return refused(label, ErrToolSource)
			}
		}
		return nil
	}
	return walk(top, 0)
}
