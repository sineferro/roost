// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/pcie/pci"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

var (
	errPCINumbers = errors.New("a function with no id or no class")
	errPCIOff     = errors.New("read as all ones, as one that is off the bus does, and no other listing gives its class")
	errPCIPart    = errors.New("a part of a function that no listing has")
)

// MaxPCIListings is the most listings one layout is made of.
const MaxPCIListings = 16

// PCILayout is the PCI functions that the operating system of one computer sees, at the firmware it was listed under.
type PCILayout struct {
	Header `yaml:",inline"`
	Source PCISource `yaml:"source"`
	// Firmware is the version of each firmware that the layout is for, by the keys of a bundle's components. A layout with
	// none is for every bundle, and is the computer's only one.
	Firmware  map[string]string `yaml:"firmware,omitempty"`
	Functions []PCIFunction     `yaml:"functions"`
}

// PCISource is what a layout was made of: where it was listed, in words, and the listings.
type PCISource struct {
	From     string       `yaml:"from"`
	Listings []PCIListing `yaml:"listings"`
}

// PCIListing is one listing, by its form and the SHA-256 of its bytes.
type PCIListing struct {
	Form   pci.Form `yaml:"form"`
	SHA256 string   `yaml:"sha256"`
}

// PCIFunction is a function of a layout.
type PCIFunction struct {
	pci.Function `yaml:",inline"`
	// Part is the component of the hardware that the function is of, empty where that is not known.
	Part string `yaml:"part,omitempty"`
	// Unsaid names each fact that no listing gave, in the order of PCIFacts: exactly those that are not there.
	Unsaid []string `yaml:"unsaid,omitempty"`
}

// PCIFacts are the facts of a function that a layout may be without, by their keys. The bus is a bridge's alone.
var PCIFacts = []string{"root", "parent", "bus", "subsystem", "revision", "numa", "link", "maxLink"}

// unsaid are the facts of f that are not there. The root of a function with a parent is its parent's, and a function on the
// bus of a root has no parent. On another bus the parent is unsaid though there may be none, as for a virtual function of an
// endpoint of the root complex: no listing tells the two apart.
func unsaid(f *pci.Function) []string {
	missing := map[string]bool{
		"root":      f.Root == nil && f.Parent == nil,
		"parent":    f.Parent == nil && !f.OnRoot(),
		"bus":       f.Secondary == nil && f.Class != nil && f.Class.Bridge(),
		"subsystem": f.Subsystem == nil,
		"revision":  f.Revision == nil,
		"numa":      f.NUMA == nil,
		"link":      f.Link == nil,
		"maxLink":   f.MaxLink == nil,
	}
	var out []string
	for _, fact := range PCIFacts {
		if missing[fact] {
			out = append(out, fact)
		}
	}
	return out
}

// NewPCILayout is the layout that the listings of one computer give together, from saying where they were taken, for the
// firmware given, with the component that each function in parts is of.
func NewPCILayout(from string, firmware map[string]string, parts map[pci.Address]string, listings ...*pci.Listing) (
	*PCILayout, error) {
	fs, err := pci.Join(listings...)
	if err != nil {
		return nil, fmt.Errorf("platform: %w", err)
	}
	l := &PCILayout{Header: Header{APIVersion: yamlfile.APIVersion, Kind: "PCILayout"}, Source: PCISource{From: from},
		Firmware: firmware}
	for _, x := range listings {
		l.Source.Listings = append(l.Source.Listings, PCIListing{x.Form, x.SHA256})
	}
	named := 0
	for _, f := range fs {
		switch {
		case f.ID == nil:
			return nil, fmt.Errorf("platform: %w", errPCINumbers)
		case f.Class == nil: // only what a listing found so has an id alone
			return nil, fmt.Errorf("platform: function %s %w", f.Address, errPCIOff)
		}
		part, ok := parts[f.Address]
		if ok {
			named++
		}
		l.Functions = append(l.Functions, PCIFunction{f, part, unsaid(&f)})
	}
	if named != len(parts) {
		return nil, fmt.Errorf("platform: %w", errPCIPart)
	}
	return l, nil
}

// MarshalYAML writes a function on one line, so that a layout reads as a listing and two of them compare line by line. Its
// hexadecimal texts are all quoted, not only those that would else read as numbers.
func (f PCIFunction) MarshalYAML() (any, error) {
	type plain PCIFunction
	var n yaml.Node
	if err := n.Encode(plain(f)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	for key, v := range yamlfile.Pairs(&n) {
		if v.Kind == yaml.ScalarNode && key.Value != "numa" && key.Value != "part" {
			v.Style = yaml.DoubleQuotedStyle
		}
	}
	return &n, nil
}

// check holds the layout to its rules, and to the hardware of its tree.
func (l *PCILayout) check(h *Hardware) error {
	bad := func(at, why string) error { return &fault.Error{Kind: ErrMalformed, At: at, Why: why} }
	switch {
	case !value(l.Source.From):
		return bad("/source/from", "no words, or too many")
	case len(l.Source.Listings) == 0 || len(l.Source.Listings) > MaxPCIListings:
		return bad("/source/listings", "no listing, or too many")
	case l.Firmware != nil && len(l.Firmware) == 0:
		return bad("/firmware", "firmware written empty")
	case len(l.Functions) == 0:
		return bad("/functions", "no function")
	}
	if err := fault.Each("listings", l.Source.Listings, func(x PCIListing) error {
		if !slices.Contains(pci.Forms, x.Form) || !digest.MatchString(x.SHA256) {
			return bad("", "a form there is none of, or a digest that is not 64 lower-case hex digits")
		}
		return nil
	}); err != nil {
		return fault.Under(err, "source")
	}
	if err := fault.Values("firmware", l.Firmware, func(key, version string) error {
		if !firmwareOf(h, key) || !value(version) {
			return &fault.Error{Kind: ErrReference, Why: "a version for no component's firmware, or one out of bounds"}
		}
		return nil
	}); err != nil {
		return err
	}
	fs := make([]pci.Function, len(l.Functions))
	for i := range l.Functions {
		fs[i] = l.Functions[i].Function
	}
	if err := fault.Each("functions", l.Functions, func(f PCIFunction) error {
		_, known := h.Components[f.Part]
		switch {
		case f.ID == nil || f.Class == nil:
			return bad("", errPCINumbers.Error())
		case !slices.Equal(f.Unsaid, unsaid(&f.Function)):
			return bad("/unsaid", "not the facts that are left out, each once and in order")
		case f.Part != "" && !known:
			return &fault.Error{Kind: ErrReference, At: "/part", Why: "no component of the hardware"}
		}
		return nil
	}); err != nil {
		return err
	}
	if i, err := pci.Check(fs); err != nil {
		return fault.Under(bad("", err.Error()), "functions", i)
	}
	return nil
}

// pciLayout is a layout of the tree, by its computer and its file.
type pciLayout struct {
	computer, file string
	*PCILayout
}

// PCIPath is the file of a tree that holds the layout name of computer.
func PCIPath(computer, name string) string { return "pci/" + computer + "/" + name + ".yaml" }

// pciLayouts reads every layout of the tree, with those in instead, by path, in place of the tree's own.
func (r *reader) pciLayouts(h *Hardware, instead map[string][]byte) ([]pciLayout, error) {
	files, err := fs.Glob(r.fsys, PCIPath("*", "*"))
	if err != nil {
		return nil, fmt.Errorf("platform: pci %w", ErrRead)
	}
	files = slices.AppendSeq(files, maps.Keys(instead))
	slices.Sort(files)
	var out []pciLayout
	for _, file := range slices.Compact(files) {
		computer := path.Base(path.Dir(file))
		if strings.HasPrefix(computer, ".") || !naming.ValidFile(path.Base(file)) {
			continue // a dotfile; anything else that is outside the layout is refused as stray
		}
		if _, ok := h.Computers[computer]; !ok {
			return nil, refusal(file, ErrReference, "a computer the hardware does not have")
		}
		l := &PCILayout{}
		if data, ok := instead[file]; ok {
			err = r.document(file, "PCILayout", data, l)
		} else {
			err = r.decode(file, "PCILayout", l, false)
		}
		if err != nil {
			return nil, err
		}
		if err := l.check(h); err != nil {
			return nil, fmt.Errorf("platform: %s %w", file, err)
		}
		for _, o := range out {
			if o.computer == computer && !apart(o.Firmware, l.Firmware) {
				return nil, refusal(file, ErrMalformed, "two layouts of a computer that one bundle could have")
			}
		}
		out = append(out, pciLayout{computer, file, l})
	}
	return out, nil
}

// apart says whether no bundle can state both the versions a and b.
func apart(a, b map[string]string) bool {
	for key, version := range a {
		if other, ok := b[key]; ok && other != version {
			return true
		}
	}
	return false
}

// pciAt are the layouts for the versions a bundle states, by computer.
func pciAt(ls []pciLayout, components map[string]string) map[string]*PCILayout {
	var out map[string]*PCILayout
	for _, l := range ls {
		if fits := !slices.ContainsFunc(slices.Collect(maps.Keys(l.Firmware)), func(key string) bool {
			return components[key] != l.Firmware[key]
		}); fits {
			if out == nil {
				out = map[string]*PCILayout{}
			}
			out[l.computer] = l.PCILayout
		}
	}
	return out
}

// CheckPCILayout holds data, as the layout name of computer, to its rules and to the hardware and the other layouts of the tree
// at the root of fsys, as a load of the tree with that file would.
func CheckPCILayout(fsys fs.FS, computer, name string, data []byte) error {
	_, err := pciTree(fsys, map[string][]byte{PCIPath(computer, name): data})
	return err
}

// ReadPCILayout is the layout name of computer in the tree at the root of fsys, held to the rules that CheckPCILayout holds one
// to.
func ReadPCILayout(fsys fs.FS, computer, name string) (*PCILayout, error) {
	ls, err := pciTree(fsys, nil)
	if err != nil {
		return nil, err
	}
	file := PCIPath(computer, name)
	i := slices.IndexFunc(ls, func(l pciLayout) bool { return l.file == file })
	if i < 0 {
		return nil, refusal(file, ErrMissing, "")
	}
	return ls[i].PCILayout, nil
}

// pciTree is every layout of the tree at the root of fsys, with those in instead as pciLayouts takes them.
func pciTree(fsys fs.FS, instead map[string][]byte) ([]pciLayout, error) {
	r := reader{fsys: fsys}
	var h Hardware
	if err := r.decode("hardware.yaml", "Hardware", &h, false); err != nil {
		return nil, err
	}
	return r.pciLayouts(&h, instead)
}
