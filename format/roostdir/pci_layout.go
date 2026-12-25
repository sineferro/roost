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

// The refusals of a file that is written into a roost, or read by its name.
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
	dir, in := platforms+"/"+tree, platform.PCIPath(computer, name)
	root, err := r.pciTree(tree, computer, name)
	if err != nil {
		return "", err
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

// PCILayout is the layout name of computer in the platform tree, and its file's path in the roost.
func (r *Roost) PCILayout(tree, computer, name string) (*platform.PCILayout, string, error) {
	root, err := r.pciTree(tree, computer, name)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	dir := platforms + "/" + tree
	l, err := platform.ReadPCILayout(root.FS(), computer, name)
	if err != nil {
		return nil, "", fmt.Errorf("roost: %s: %w", dir, err)
	}
	return l, dir + "/" + platform.PCIPath(computer, name), nil
}

// pciTree is the directory of the platform tree, for a layout name of computer, which are ids.
func (r *Roost) pciTree(tree, computer, name string) (*os.Root, error) {
	dir := platforms + "/" + tree
	if !naming.Valid(tree) {
		return nil, refused(platforms, ErrNoTree)
	}
	if !naming.Valid(computer) || !naming.Valid(name) {
		return nil, refused(dir+"/pci", ErrName)
	}
	root, err := r.root.OpenRoot(dir)
	if err != nil {
		return nil, refused(platforms, ErrNoTree)
	}
	return root, nil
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
