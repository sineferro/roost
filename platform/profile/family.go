// SPDX-License-Identifier: BSD-3-Clause

package profile

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/clone"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
	"go.yaml.in/yaml/v3"
)

// Where a family came from: the build's own, or a roost's.
const (
	Embedded = "embedded"
	Roost    = "roost"
)

// DMTF is the baseline of a plain Redfish service.
const DMTF = "dmtf"

//go:embed baselines/*.yaml
var baselines embed.FS

// The limits on a directory of families: bytes per file, files, and bytes in all; and on one file, its nodes, the
// entries of one mapping or sequence, and its nesting. A hand-written file is decoded at several hundred times its
// size, so one is at most 384 KiB.
var maxFile, maxFiles, maxTotal, maxNodes, maxWidth, maxDepth = 384 << 10, 256, 16 << 20, 64 << 10, 4 << 10, 64

// maxDecoded bounds the nodes one load decodes from the directories it is given: each family's defaults and each of
// its images are decoded merged over what they overlay, so every image decodes the defaults again.
var maxDecoded = 1 << 20

// The refusals of a family file, after the yamlfile kinds, which name the file, and the line and the place in it.
var (
	ErrClash    = errors.New("has the name of another family")
	ErrBaseline = errors.New("names no baseline this build has")
	ErrDecoded  = errors.New("takes the families over the nodes they may decode")
	ErrInvalid  = errors.New("is not a valid family")
)

// The refusals of a directory of families.
var (
	ErrTooMany = errors.New("holds more files than allowed")
	ErrStray   = errors.New("holds a file that is not a family's")
)

// family is one family file: the baseline it overlays, its defaults over that, the profile of each of its BMC images over
// the defaults, and its rules. A baseline's own file names none, and a family names only a baseline, so overlays never
// chain. An image gives the parts of the key its family's image pattern names, and no others.
type family struct {
	APIVersion string    `yaml:"apiVersion"`
	Kind       string    `yaml:"kind"`
	Baseline   string    `yaml:"baseline"`
	Defaults   yaml.Node `yaml:"defaults"`
	Images     []struct {
		Line    string    `yaml:"line"`
		Channel string    `yaml:"channel"`
		Version string    `yaml:"version"`
		Profile yaml.Node `yaml:"profile"`
	} `yaml:"images"`
	CaptureRules `yaml:",inline"`
}

// loading is one load of families into t. base holds each baseline's defaults by name once the baselines are in.
type loading struct {
	t    Table
	base map[string]*yaml.Node
}

// Families is the table of the built-in baselines and the families in each of fsys, a directory of <name>.yaml files,
// whose dotfiles are not read. A family is named by its file and overlays a baseline; one whose name a baseline or
// another family has is refused. A family from fsys gives each of its values a source, which may be a capture. One
// budget bounds what the families of fsys decode. No error quotes what was read.
func Families(fsys ...fs.FS) (Table, error) {
	given := make([]familyDir, 0, len(fsys))
	for _, dir := range fsys {
		if given = append(given, readDir(dir)); given[len(given)-1].err != nil {
			break
		}
	}
	key, whole := keyOf(given)
	if t, ok := families.Get(key); whole && ok {
		return t, nil
	}
	l, err := baselined()
	if err != nil {
		return Table{}, err
	}
	budget := decoder(maxDecoded)
	for _, d := range given {
		if err := l.decode(d, true, budget); err != nil {
			return Table{}, err
		}
		if d.err != nil {
			return Table{}, d.err
		}
	}
	families.Put(key, l.t)
	return clone.Of(l.t), nil
}

// families holds the tables decoded so far by what they were decoded of: a roost opened again, or another with the same
// families, decodes none of them.
var families = &clone.Memo[Table]{Most: 32, Bytes: 32 << 20}

// familyDir is the family files of a directory as read, in name order, and the refusal that stopped the reading.
type familyDir struct {
	files []familyFile
	err   error
}

type familyFile struct {
	name string
	data []byte
}

// keyOf names the files read and the bounds they are read and decoded within, with the bytes they hold; whole says
// that every directory was read to its end.
func keyOf(given []familyDir) (key string, whole bool) {
	h := sha256.New()
	fmt.Fprintln(h, maxFile, maxFiles, maxTotal, maxNodes, maxWidth, maxDepth, maxDecoded)
	for _, d := range given {
		if d.err != nil {
			return "", false
		}
		fmt.Fprintln(h, "dir", len(d.files))
		for _, f := range d.files {
			fmt.Fprintln(h, f.name, len(f.data))
			h.Write(f.data)
		}
	}
	return string(h.Sum(nil)), true
}

// baselined is a load holding the built-in baselines alone.
func baselined() (*loading, error) {
	sub, err := fs.Sub(baselines, "baselines")
	if err != nil {
		return nil, err
	}
	l := &loading{t: Table{Defaults: map[string]Profile{}, Images: map[Key]Profile{}, Places: map[Key]string{},
		Rules: map[string]CaptureRules{}, Origins: map[string]string{}}}
	d := readDir(embedded{sub})
	if err := l.decode(d, false, decoder(builtInDecoded)); err != nil {
		return nil, err
	}
	return l, d.err
}

// builtInDecoded bounds the baselines' directory, though it is fixed.
const builtInDecoded = 1 << 20

func decoder(nodes int) *yamlfile.Reader {
	return yamlfile.New(yamlfile.Limits{Nodes: nodes, Width: maxWidth, Depth: maxDepth,
		KeyWork: 2 * maxWidth * maxWidth})
}

// embedded is a directory compiled in, whose files cannot block an open, so its stat may open them.
type embedded struct{ fs.FS }

func (e embedded) Stat(name string) (fs.FileInfo, error) { return fs.Stat(e.FS, name) }

// readDir reads dir's family files, within the bounds, up to the first it is refused.
func readDir(dir fs.FS) familyDir {
	names, err := listed(dir)
	if err != nil {
		return familyDir{err: err}
	}
	files := yamlfile.New(yamlfile.Limits{Bytes: maxFile, Files: maxFiles, Total: maxTotal})
	var d familyDir
	for _, file := range names {
		data, err := files.File(dir, file)
		if err != nil {
			d.err = refused(file, err)
			break
		}
		d.files = append(d.files, familyFile{file, data})
	}
	return d
}

// decode adds the families of the files read in d to l, each decoded within budget; given, they are held to a source on
// every value. While l holds no baselines, the files are the baselines.
func (l *loading) decode(d familyDir, given bool, budget *yamlfile.Reader) error {
	baselines := l.base == nil
	defaults := map[string]*yaml.Node{}
	for _, ff := range d.files {
		file, data := ff.name, ff.data
		name := strings.TrimSuffix(file, ".yaml")
		if _, ok := l.t.Defaults[name]; ok {
			return refused(file, ErrClash)
		}
		f, err := read(data)
		if err != nil {
			return refusedIn(file, err, data)
		}
		over := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if !baselines {
			if over = l.base[f.Baseline]; over == nil {
				return refusedIn(file, fault.New(ErrBaseline, "/baseline: "), data)
			}
		}
		if given {
			if err := f.sourced(); err != nil {
				return refusedIn(file, err, data)
			}
		}
		l.t.Origins[name] = Embedded
		if given {
			l.t.Origins[name] = Roost
		}
		if defaults[name], err = f.into(l.t, name, over, budget); err != nil {
			return refusedIn(file, err, data)
		}
	}
	if baselines {
		l.base = defaults
	}
	return nil
}

// refusedIn is the refusal of the family file that data holds.
func refusedIn(file string, err error, data []byte) error {
	return refused(file, yamlfile.Refused(ErrInvalid, err, data))
}

func refused(file string, err error) error { return fmt.Errorf("profile: family %s %w", file, err) }

// listed is dir's family files by name, refused if another file is there, or more than the files allowed.
func listed(dir fs.FS) ([]string, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, fmt.Errorf("profile: the families directory %w", yamlfile.ErrRead)
	}
	defer d.Close()
	entries, err := yamlfile.Entries(d, maxFiles)
	switch {
	case errors.Is(err, yamlfile.ErrEntries):
		return nil, fmt.Errorf("profile: the families directory %w: at most %d", ErrTooMany, maxFiles)
	case err != nil:
		return nil, fmt.Errorf("profile: the families directory %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !naming.ValidFile(e.Name()) {
			return nil, fmt.Errorf("profile: the families directory %w", ErrStray)
		}
		names = append(names, e.Name())
	}
	return names, nil
}

// FileBytes is the most bytes a family file may hold.
func FileBytes() int { return maxFile }

// ImageBytes is the longest name of an image Cut reads.
func ImageBytes() int { return maxName }

// FileNodes is the most YAML nodes a family file may hold, counted before it is parsed.
func FileNodes() int { return maxNodes }

// read parses one family file within its limits.
func read(data []byte) (*family, error) {
	y := yamlfile.New(yamlfile.Limits{Bytes: maxFile, Nodes: maxNodes, Width: maxWidth, Depth: maxDepth,
		KeyWork: 2 * maxWidth * maxWidth})
	var f family
	if err := y.Document(data, "Family", &f, nil); err != nil {
		return nil, err
	}
	return &f, nil
}

// sourced refuses a value f gives that lacks its source or its value, one that holds a null where it would read as left out,
// and a number not written as every number of a roost is. A null in a value's place is none: it removes the one under it.
func (f *family) sourced() error {
	if err := sourced(&f.Defaults, atDefaults); err != nil {
		return err
	}
	for i := range f.Images {
		if err := sourced(&f.Images[i].Profile, atImage(i)); err != nil {
			return err
		}
	}
	return nil
}

func sourced(p *yaml.Node, at string) error {
	if err := nulledIPMI(p, at); err != nil {
		return err
	}
	if err := yamlfile.Numbers(profileType, p, at); err != nil {
		return err
	}
	var err error
	valuesOf(profileType, p, at, func(t reflect.Type, at string, n *yaml.Node) {
		keys := keysOf(n)
		switch {
		case err != nil || n.Kind != yaml.MappingNode:
		case !slices.Contains(keys, "from"):
			err = invalid(at + ": a value without its source")
		case !slices.Contains(keys, "value"):
			err = invalid(at + ": a value without its value key")
		default:
			err = yamlfile.Nulls(t, n, at)
		}
	})
	return err
}

var profileType = reflect.TypeFor[Profile]()

// valuesOf marks each node of n that stands where t holds a Value, by its place in t and never by its keys, so a
// relayed controller may be named value or from. Each is marked with its type and with its place under at.
func valuesOf(t reflect.Type, n *yaml.Node, at string, mark func(t reflect.Type, at string, n *yaml.Node)) {
	if t.Implements(valueType) {
		mark(t, at, n)
		return
	}
	if n.Kind != yaml.MappingNode {
		return
	}
	for k, v := range yamlfile.Pairs(n) {
		at := at + "/" + fault.Key(k.Value)
		switch t.Kind() {
		case reflect.Map:
			valuesOf(t.Elem(), v, at, mark)
		case reflect.Struct:
			for j := range t.NumField() {
				if name, _, _ := strings.Cut(t.Field(j).Tag.Get("yaml"), ","); name == k.Value {
					valuesOf(t.Field(j).Type, v, at, mark)
				}
			}
		}
	}
}

// keysOf is a mapping's keys as written; none for any other node.
func keysOf(n *yaml.Node) []string {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	keys := make([]string, 0, len(n.Content)/2)
	for k := range yamlfile.Pairs(n) {
		keys = append(keys, k.Value)
	}
	return keys
}

// into decodes f's defaults over base, and each image over them, into t, every merged tree counted against budget
// before it is decoded. It returns the defaults as merged.
func (f *family) into(t Table, name string, base *yaml.Node, budget *yamlfile.Reader) (*yaml.Node, error) {
	defaults, err := overlaid(budget, base, &f.Defaults)
	if err != nil {
		return nil, fault.Below(err, atDefaults)
	}
	p, err := decoded(defaults, atDefaults)
	if err != nil {
		return nil, err
	}
	t.Defaults[name] = withTransition(p, &f.Defaults)
	if err := f.check(); err != nil {
		return nil, err
	}
	t.Rules[name] = f.CaptureRules
	parts := f.Key.Parts()
	for i, l := range f.Images {
		k := Key{Family: name, Line: l.Line, Channel: l.Channel, Version: l.Version}
		_, twice := t.Images[k]
		if twice || !k.has(parts) {
			return nil, invalid("/images/" + strconv.Itoa(i) +
				": an image not named by the parts its family's key names, or named twice")
		}
		n, err := overlaid(budget, defaults, &l.Profile)
		if err != nil {
			return nil, fault.Below(err, atImage(i))
		}
		if p, err = decoded(n, atImage(i)); err != nil {
			return nil, err
		}
		t.Images[k], t.Places[k] = withTransition(p, &f.Defaults, &l.Profile), atImage(i)
	}
	return defaults, nil
}

// withTransition is p, which overlays has laid over a baseline, with the baseline's form for a transition under way gone where
// they give the machine's refusals a form and that none: Writes.Transition says why.
func withTransition(p Profile, overlays ...*yaml.Node) Profile {
	gives := func(form string) bool {
		return slices.ContainsFunc(overlays, func(n *yaml.Node) bool { return yamlfile.Below(n, "writes", form) != nil })
	}
	if gives("machine") && !gives("transition") {
		p.Writes.Transition = Value[Refusal]{}
	}
	return p
}

// overlaid is patch merged over target, counted against budget; an absent patch leaves target as it is.
func overlaid(budget *yamlfile.Reader, target, patch *yaml.Node) (*yaml.Node, error) {
	merged := target
	switch patch.Kind {
	case 0:
	case yaml.MappingNode:
		values := map[*yaml.Node]bool{}
		valuesOf(profileType, patch, "", func(_ reflect.Type, _ string, n *yaml.Node) { values[n] = true })
		var err error
		// A value given over another replaces it whole: a part kept would carry the source of what it does not restate.
		if merged, err = yamlfile.Merge(target, patch, maxWidth, func(n *yaml.Node) bool { return values[n] }); err != nil {
			return nil, err
		}
	default:
		return nil, invalid("a profile that is not a mapping")
	}
	if err := budget.Walk(merged); errors.Is(err, yamlfile.ErrNodes) {
		return nil, ErrDecoded
	} else if err != nil {
		return nil, err
	}
	return merged, nil
}

// The places of a file's profiles.
const atDefaults = "/defaults"

func atImage(i int) string { return fmt.Sprintf("/images/%d/profile", i) }

// decoded is the profile n holds, checked. A refusal names its place under at, where the file gives the profile: what it was
// merged over was checked before it, so what is refused is the file's own there.
func decoded(n *yaml.Node, at string) (Profile, error) {
	var p Profile
	err := yamlfile.Decode(n, &p)
	if err == nil {
		err = cmp.Or(p.check(), p.IPMI.check("/ipmi"))
	}
	return p, fault.Below(err, at)
}
