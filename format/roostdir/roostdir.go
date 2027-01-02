// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"sync"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/yamlfile"
)

// The layout: the file that marks a roost, and the directories of its kinds.
const (
	marker    = "roost.yaml"
	families  = "families"
	platforms = "platforms"
	sanitizer = "sanitizer"
)

// What init writes. The ignore file keeps what the tools write under captures/ by default out of the roost's history,
// and lets the tools' check that their output is ignored pass there; a sanitized unit is added by name.
const (
	roostYAML = "apiVersion: " + yamlfile.APIVersion + "\nkind: Roost\n"
	ignore    = "/captures/raw/\n/captures/sanitized/*\n"
)

// SanitizedDir is where a roost keeps its sanitized captures, one directory each with its report beside it.
const SanitizedDir = "captures/sanitized"

// WaiversDir is where a roost keeps the waivers each sanitized capture's report is verified with, as <capture>.jsonl.
const WaiversDir = "waivers"

// others are the directories at a roost's top that other programs keep files in. A check reads nothing of them, and its notice
// of a stray directory would read as a mistake.
var others = []string{"networks", "sites"}

// MaxPlatforms is the most platform trees of a roost, and MaxBundles the most bundles of one, which with the tree's other
// files stay within the files one tree read takes.
const MaxPlatforms, MaxBundles = 256, 256

// The limits a test lowers: those, the marker's bytes and nesting, and the bytes a check reads of every tree in all.
var maxPlatforms, maxBundles, maxMarker, maxMarkerDepth, maxPlatformBytes = MaxPlatforms, MaxBundles, 4 << 10, 8, 256 << 20

// maxTop is the most entries of the roost's top, its dotfiles aside, that a check looks through for a stray directory.
var maxTop = 4096

// The errors of a directory that cannot be used as asked, which are the caller's to fix, unlike a roost refused.
var (
	ErrNoDir    = errors.New("roost: the directory is not there, or is not a directory")
	ErrNotEmpty = errors.New("roost: the directory is not empty")
	ErrMake     = errors.New("roost: the directory cannot be made")
)

// The refusals of a roost, after the yamlfile kinds, each naming where in the layout and quoting nothing.
var (
	ErrLayout       = errors.New("is not laid out as a roost")
	ErrTooMany      = errors.New("holds more entries than allowed")
	ErrBytes        = errors.New("take the roost over the bytes a check reads")
	ErrNoSuchBundle = errors.New("has no such bundle")
	ErrNoRuleFile   = errors.New("names a rule file the roost does not hold")
	ErrNoAct        = errors.New("has an OEM command of an act that no reset does")
	ErrIPMIUsers    = errors.New("has bundles that serve IPMI and differ in the ipmi.users of their family")
	ErrSetKey       = errors.New("has a key where its family reads no image name, or none where it reads one")
)

// errStray refuses an entry of a kind's directory that the layout does not name.
var errStray = fmt.Errorf("%w: an entry outside the layout; a later release may know it", ErrLayout)

// Roost is an open roost: its directory, its families directory when it has one, its sanitizer directory once it was asked
// for, and what its platform trees may still be read for.
type Roost struct {
	root, families, sanitizer *os.Root
	read                      budget
	mu                        sync.Mutex
	trees                     map[string]treeRead // each platform tree read so far, by name
}

// Init makes dir a roost: dir, which must be absent or empty, gains the marker, the ignore file and the kinds'
// directories. Its parent must exist.
func Init(dir string) error {
	made := os.Mkdir(dir, 0o750)
	if made != nil && !errors.Is(made, fs.ErrExist) {
		return ErrMake
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ErrNoDir
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return ErrMake
	}
	names, err := d.Readdirnames(1)
	d.Close()
	switch {
	case len(names) > 0:
		return ErrNotEmpty
	case err != nil && !errors.Is(err, io.EOF):
		return ErrMake
	}
	if err := fill(root); err != nil {
		if made == nil {
			_ = os.Remove(dir)
		}
		return ErrMake
	}
	return nil
}

// fill makes what a new roost holds: the ignore file first, so that git never sees a capture, and the marker last, so that
// what is cut short is no roost. An error removes what was made, and nothing else.
func fill(root *os.Root) (err error) {
	var made []string
	defer func() {
		if err != nil {
			for _, name := range slices.Backward(made) {
				_ = root.Remove(name)
			}
		}
	}()
	for _, f := range []struct{ name, body string }{{".gitignore", ignore}, {families, ""}, {platforms, ""},
		{marker, roostYAML}} {
		if f.body == "" {
			err = root.Mkdir(f.name, 0o750)
		} else {
			err = create(root, f.name, f.body)
		}
		if err != nil {
			return err
		}
		made = append(made, f.name)
	}
	return nil
}

func create(root *os.Root, name, body string) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if err = cmp.Or(err, f.Close()); err != nil {
		_ = root.Remove(name)
	}
	return err
}

// Open opens the roost at dir: a directory whose marker is a Roost's, and whose families, if it has any, are a
// directory within it. A link where a kind's directory belongs is refused, not followed.
func Open(dir string) (*Roost, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrNoDir
	}
	r := &Roost{root: root, read: budget{left: maxPlatformBytes}}
	if err := marked(root); err != nil {
		r.Close()
		return nil, err
	}
	switch ok, err := kind(root, families, families); {
	case err != nil:
		r.Close()
		return nil, err
	case ok:
		if r.families, err = root.OpenRoot(families); err != nil {
			r.Close()
			return nil, refused(families, yamlfile.ErrRead)
		}
	}
	return r, nil
}

// Dir is the roost's directory, which a sanitized capture is opened in by name.
func (r *Roost) Dir() *os.Root { return r.root }

// Close lets the roost go.
func (r *Roost) Close() error {
	if r.families != nil {
		r.families.Close()
	}
	if r.sanitizer != nil {
		r.sanitizer.Close()
	}
	return r.root.Close()
}

// kind reports whether root holds the directory name, called label in errors, refusing anything else there, a link
// included.
func kind(root *os.Root, name, label string) (bool, error) {
	fi, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, refused(label, yamlfile.ErrRead)
	case !fi.IsDir():
		return false, refused(label, fmt.Errorf("%w: not a directory", ErrLayout))
	}
	return true, nil
}

// marked refuses a directory whose marker is missing, or is not a Roost's alone.
func marked(root *os.Root) error {
	y := yamlfile.New(yamlfile.Limits{Bytes: maxMarker, Files: 1, Total: maxMarker, Nodes: maxMarker, Width: maxMarker,
		Depth: maxMarkerDepth, KeyWork: 2 * maxMarker * maxMarker})
	data, err := y.File(root.FS(), marker)
	if err != nil {
		return refused(marker, err)
	}
	if err := y.Document(data, "Roost", new(platform.Header), nil); err != nil {
		return refused(marker, err)
	}
	return nil
}

func refused(name string, err error) error { return fmt.Errorf("roost: %s %w", name, err) }

// placed is err with the place it stands at, a JSON pointer in the file it is told of, or a file and one in it.
func placed(err error, at string, arg ...any) error {
	return fmt.Errorf("%w: "+at, append([]any{err}, arg...)...)
}

// topNotices names each directory at the roost's top that neither the layout nor another program has, which may be a kind's
// misspelled, and each symbolic link but one to a file in the roost. A site may keep what it likes there, so none is refused,
// nor is a top that cannot be looked through.
func (r *Roost) topNotices() (notices []string) {
	const unread = "so nothing in it was checked"
	var es []fs.DirEntry
	d, err := r.root.Open(".")
	if err == nil {
		es, err = yamlfile.Entries(d, maxTop)
		d.Close()
	}
	if err != nil {
		return []string{"the roost's top was not looked through for directories that no roost has"}
	}
	directory := func(e fs.DirEntry) bool {
		if e.Type()&fs.ModeSymlink == 0 {
			return e.IsDir()
		}
		fi, err := r.root.Stat(e.Name())
		return err != nil || fi.IsDir()
	}
	for _, e := range es {
		switch name := e.Name(); {
		case !directory(e) || slices.Contains(digested, name) || slices.Contains(others, name) || name == WaiversDir ||
			name == path.Dir(SanitizedDir):
		case naming.Valid(name):
			notices = append(notices, name+" is no directory that a roost has, "+unread)
		default:
			notices = append(notices, "a directory at the roost's top is none that a roost has, "+unread)
		}
	}
	slices.Sort(notices)
	return slices.Compact(notices)
}

// suiteNotices names each family that states the limit of a cipher suite and leaves suiteLimits out, in its defaults or for
// an image, so that no login is held to what may have been meant to hold it.
func suiteNotices(table profile.Table) (notices []string) {
	tells := func(p profile.Profile) bool {
		return p.IPMI.SuiteLimits.From == profile.Provisional &&
			slices.ContainsFunc(p.IPMI.CipherSuites.V, func(c profile.CipherSuite) bool { return c.Limit != 0 })
	}
	for _, fam := range slices.Sorted(maps.Keys(table.Defaults)) {
		found := tells(table.Defaults[fam])
		for k, p := range table.Images {
			found = found || k.Family == fam && tells(p)
		}
		if found {
			notices = append(notices, families+"/"+fam+".yaml limits a cipher suite and leaves out suiteLimits, "+
				"so no login is held to the limit")
		}
	}
	return notices
}

// Families is the roost's directory of families; one the roost does not have holds none.
func (r *Roost) Families() fs.FS {
	if r.families == nil {
		// The zero embed.FS is an empty directory.
		return embed.FS{}
	}
	return r.families.FS()
}

// Checked reads the roost as a run would, and every file of its kinds: the families serve loads, each over its baseline,
// each platform tree for each of its bundles, and each machine, whose family and platform tree must be there; each rack and
// each hall, against the platforms and the racks it names; each device, each SNMP table and each plant; each tool, and
// the sources it names, without running a build; and each scenario, against them. It reads nothing outside the layout,
// and no capture of a machine; the sanitized captures a tree names are the callers', who read them within a budget of
// their own. It returns what it read: the families, each platform tree loaded once, and each machine with the variants
// it is checked in, at most so many in all.
func (r *Roost) Checked() (*Checked, error) {
	table, err := profile.Families(r.Families())
	if err != nil {
		return nil, err
	}
	notices, err := r.checkRuleFiles(table)
	if err != nil {
		return nil, err
	}
	notices = append(notices, familyNotices(table)...)
	names, err := r.treeNames()
	if err != nil {
		return nil, err
	}
	trees := map[string]*loaded{}
	for _, name := range names {
		if trees[name], err = r.tree(name); err != nil {
			return nil, err
		}
	}
	if err := checkActs(table); err != nil {
		return nil, err
	}
	var ms []*seen
	shown := newPlaces(names, trees)
	err = r.EachMachine(func(name string, m *machinefile.Machine) error {
		switch {
		case !table.Has(m.Family):
			return refused(machines+"/"+name+".yaml", ErrNoFamily)
		case m.Platform != "" && trees[m.Platform] == nil:
			return refused(machines+"/"+name+".yaml", ErrNoTree)
		}
		shown.of(name, m)
		s := &seen{name: name, family: m.Family, platform: m.Platform, switches: m.Switches}
		var tree []string
		if t := trees[m.Platform]; t != nil {
			tree, s.bundles = t.caps, t.bundles
		}
		s.offers = machinefile.Offers(m, table, tree)
		ms = append(ms, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	wet, apart, err := r.checkDevices()
	if err != nil {
		return nil, err
	}
	standing, err := r.checkPlaces(names, trees, wet)
	if err != nil {
		return nil, err
	}
	tableNotices, err := r.checkSNMPTables()
	if err != nil {
		return nil, err
	}
	plantNotices, err := r.checkPlants()
	if err != nil {
		return nil, err
	}
	held, err := r.checkTools()
	if err != nil {
		return nil, err
	}
	shown.end(names)
	named, err := r.checkGoldens()
	if err != nil {
		return nil, err
	}
	acts, idle, err := r.checkScenarios(table, ms, held, named)
	if err != nil {
		return nil, err
	}
	if err := checkKeys(table, names, trees); err != nil {
		return nil, err
	}
	entries, err := checkCaptures(names, trees, ms)
	if err != nil {
		return nil, err
	}
	ch, err := launches(names, trees, ms, entries)
	if ch != nil {
		ch.acts, ch.emulated = acts, emulations(names, trees)
		ch.notices = slices.Concat(r.topNotices(), r.linkNotices(), notices, suiteNotices(table),
			treeNotices(table, names, trees), standing, apart, tableNotices,
			plantNotices, shown.notices, idle, r.captureNotices(names, trees))
	}
	return ch, err
}

// Capabilities are the names of the capabilities the platform tree name switches on, in any set any of its bundles
// selects, and the needs that derivedNeeds adds, sorted: read with the tree, once and charged to the roost's budget, as
// its platforms are.
func (r *Roost) Capabilities(name string) ([]string, error) {
	l, err := r.tree(name)
	if err != nil {
		return nil, err
	}
	return slices.Clone(l.caps), nil
}

// derivedNeeds are what a platform tree gives a case to need: the capabilities any set of the platforms switches on, and
// divergences where any lists one in its register, firmware-steps where any has a step graph, and ipmi where any serves
// it, sorted.
func derivedNeeds(pls []*platform.Platform) []string {
	var names []string
	for _, p := range pls {
		if len(p.Divergences.Entries) > 0 {
			names = append(names, machinefile.Divergences)
		}
		if p.Steps != nil {
			names = append(names, machinefile.FirmwareSteps)
		}
		for _, s := range p.Sets {
			names = append(names, s.Capabilities.On()...)
			if s.IPMI != nil {
				names = append(names, machinefile.NeedIPMI)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
