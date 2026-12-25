// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/platform"
)

// The refusals of a file that is written into a roost.
var (
	ErrExists = errors.New("is there already")
	ErrWrite  = errors.New("cannot be written")
	ErrName   = errors.New("has a name that is no id")
)

const pciHeader = "# Made from the listings that source names. Make it again from others rather than edit it.\n"

// WritePCILayout writes l into the platform tree as the layout name of computer, and is the file's path in the roost. It
// writes nothing that a check of the roost would refuse for this file, and in place of a file that is there only on replace.
// A write that fails leaves what was there.
func (r *Roost) WritePCILayout(tree, computer, name string, l *platform.PCILayout, replace bool) (string, error) {
	dir := platforms + "/" + tree
	if !naming.Valid(tree) {
		return "", refused(platforms, ErrNoTree)
	}
	in := platform.PCIPath(computer, name)
	if !naming.Valid(computer) || !naming.Valid(name) {
		return "", refused(dir+"/pci", ErrName)
	}
	root, err := r.root.OpenRoot(dir)
	if err != nil {
		return "", refused(platforms, ErrNoTree)
	}
	defer root.Close()
	file := dir + "/" + in
	if _, err := root.Lstat(in); err == nil && !replace {
		return "", refused(file, ErrExists)
	}
	body, err := yaml.Marshal(l)
	if err != nil {
		return "", refused(file, ErrWrite)
	}
	body = append([]byte(pciHeader), body...)
	if err := platform.CheckPCILayout(root.FS(), computer, name, body); err != nil {
		return "", fmt.Errorf("roost: %s: %w", dir, err)
	}
	if err := put(root, in, body, replace); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", refused(file, ErrExists)
		}
		return "", refused(file, ErrWrite)
	}
	return file, nil
}

// put writes body as name whole or not at all, by way of a dotfile beside it, which no check reads.
func put(root *os.Root, name string, body []byte, replace bool) error {
	if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
		return err
	}
	beside := path.Dir(name) + "/." + path.Base(name) + ".new"
	f, err := root.OpenFile(beside, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err == nil && replace {
		if err = root.Rename(beside, name); err == nil {
			return nil
		}
	} else if err == nil {
		err = root.Link(beside, name)
	}
	return errors.Join(err, root.Remove(beside))
}
