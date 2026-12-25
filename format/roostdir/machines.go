// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"strings"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// machines is the layout's directory of machines.
const machines = "machines"

// The limits on a roost's machines: the bytes of one file, the files, the bytes of them all, which leave room for several
// machines at the bound of one, and their nodes in all.
var maxMachineFile, maxMachines, maxMachineTotal, maxMachineNodes = machinefile.MaxBytes, 1 << 10, 256 << 20, 16 << 20

// maxRoostNodes is the most nodes of the scenarios of a roost in all, and of its tools.
var maxRoostNodes = 1 << 20

// FitMachine holds data, a machine file to be written as machines/<name>.yaml, with the roost's machines to the limits
// they share, as a check reads them: their files, their bytes and their nodes. It reads every machine of the roost.
func (r *Roost) FitMachine(name string, data []byte) error {
	label := machines + "/" + name + ".yaml"
	nodes := nodeReader(maxMachineNodes)
	if len(data) > maxMachineFile {
		return refused(label, yamlfile.ErrBytes)
	}
	if _, err := machinefile.ReadWithin(data, nodes); err != nil {
		return refused(label, err)
	}
	return each(r, machines, maxMachines-1, maxMachineFile, maxMachineTotal-len(data), nodes, machinefile.ReadWithin,
		func(string, *machinefile.Machine) error { return nil })
}

// The refusals of a machine that names what is not there, each naming the file and quoting nothing of it.
var (
	ErrNoFamily = errors.New("names a family the roost and this build do not have")
	ErrNoTree   = errors.New("names a platform tree the roost does not have")
)

// Machine is the machine named name, read from its file.
func (r *Roost) Machine(name string) (*machinefile.Machine, error) {
	if !naming.Valid(name) {
		return nil, refused(machines, yamlfile.ErrMissing)
	}
	return one(r, machines, name, maxMachineFile, machinefile.Read)
}

// one is the file name of the roost's directory dir, of at most most bytes, read with read.
func one[T any](r *Roost, dir, name string, most int, read func([]byte) (*T, error)) (*T, error) {
	label := dir + "/" + name + ".yaml"
	d, err := r.root.OpenRoot(dir)
	if err != nil {
		return nil, refused(label, yamlfile.ErrMissing)
	}
	defer d.Close()
	data, err := yamlfile.New(yamlfile.Limits{Bytes: most, Files: 1, Total: most}).File(d.FS(), name+".yaml")
	if err != nil {
		return nil, refused(label, err)
	}
	v, err := read(data)
	if err != nil {
		return nil, refused(label, err)
	}
	return v, nil
}

// EachMachine reads the roost's machines one at a time, in name order, giving each to f, which may keep it or let it
// go. Their files share the directory's limits, and their nodes one budget. A roost with no machines directory has
// none; dotfiles are not read.
func (r *Roost) EachMachine(f func(name string, m *machinefile.Machine) error) error {
	return each(r, machines, maxMachines, maxMachineFile, maxMachineTotal,
		nodeReader(maxMachineNodes), machinefile.ReadWithin, f)
}

// each reads the files of the roost's directory dir, at most most of them, one at a time in name order, with read, and
// gives each to f. Their bytes share the limits, and their nodes are charged to nodes. A directory that is not there has none.
func each[T any](r *Roost, dir string, most, file, total int, nodes *yamlfile.Reader,
	read func([]byte, *yamlfile.Reader) (*T, error), f func(name string, v *T) error) error {
	ok, err := kind(r.root, dir, dir)
	if err != nil || !ok {
		return err
	}
	d, err := r.root.OpenRoot(dir)
	if err != nil {
		return refused(dir, yamlfile.ErrRead)
	}
	defer d.Close()
	names, err := yamlFiles(d.FS(), dir, most)
	if err != nil {
		return err
	}
	return eachFile(d, dir, names, most, file, total, nodes, read, f)
}

// nodeReader is a budget of nodes that files are charged to, each read within its own kind's width, depth and key work.
func nodeReader(budget int) *yamlfile.Reader {
	return yamlfile.New(yamlfile.Limits{Nodes: budget, Width: math.MaxInt, Depth: math.MaxInt, KeyWork: math.MaxInt})
}

// eachFile reads the files names of the directory d, called label in errors, one at a time, with read, and gives each to f.
func eachFile[T any](d *os.Root, label string, names []string, most, file, total int, nodes *yamlfile.Reader,
	read func([]byte, *yamlfile.Reader) (*T, error), f func(name string, v *T) error) error {
	files := yamlfile.New(yamlfile.Limits{Bytes: file, Files: most, Total: total})
	for _, name := range names {
		data, err := files.File(d.FS(), name)
		var v *T
		if err == nil {
			v, err = read(data, nodes)
		}
		if err != nil {
			return refused(label+"/"+name, err)
		}
		if err := f(strings.TrimSuffix(name, ".yaml"), v); err != nil {
			return err
		}
	}
	return nil
}

// yamlFiles is dir's .yaml files by name, called label in errors, refused if another file is there, or more than most.
func yamlFiles(dir fs.FS, label string, most int) ([]string, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, refused(label, yamlfile.ErrRead)
	}
	defer d.Close()
	es, err := listing(d, label, most)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range es {
		if !naming.ValidFile(e.Name()) {
			return nil, refused(label, errStray)
		}
		names = append(names, e.Name())
	}
	return names, nil
}
