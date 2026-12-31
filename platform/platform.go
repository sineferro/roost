// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
)

// Load errors. Each one Load returns wraps one of these, and names a file or a set but never quotes its content.
var (
	ErrMissing    = errors.New("is missing")
	ErrRead       = errors.New("cannot be read")
	ErrTooLarge   = errors.New("is over the size limit")
	ErrVersion    = errors.New("has an unknown version or kind")
	ErrMalformed  = errors.New("is not valid platform data")
	ErrReference  = errors.New("names something that does not exist")
	ErrTemplates  = errors.New("has no templates")
	ErrTwoSources = errors.New("has more than one template source")
	ErrChain      = errors.New("takes its templates from a set that has none of its own")
	ErrKey        = errors.New("has a key that disagrees with its primary capture")
)

// The limits on what Load reads: bytes per file and in total, files, entries in one mapping or sequence, and YAML nodes
// in one file and in total. A tree whose controller answers thousands of measures binds each in a row of its set and a
// signal of its hardware, so a file of a tree is held to the bounds a machine file is, its nodes counted before it is
// parsed.
var (
	maxFile, maxTotal, maxFiles, maxWidth = 32 << 20, 256 << 20, 1024, 32 << 10
	maxFileNodes, maxNodes                = 2 << 20, 16 << 20
)

// FileBytes is the most bytes a file of a tree may hold: Load refuses a larger one.
func FileBytes() int { return maxFile }

// TotalBytes is the most bytes the files of a tree may hold in all.
func TotalBytes() int { return maxTotal }

// Width is the most entries a mapping or a sequence of a tree's file may hold.
func Width() int { return maxWidth }

// KeyWork is the most key work, as yamlfile tallies it, the files of a tree may take in all.
func KeyWork() int { return 2 * maxWidth * maxWidth }

// TreeNodes is the most YAML nodes the files of a tree may hold in all.
func TreeNodes() int { return maxNodes }

// FileNodes is the most YAML nodes a file of a tree may hold, as counted before it is parsed.
func FileNodes() int { return maxFileNodes }

// MaxEntries is the most entries a tree holds, its directories included and its dotfiles not.
const MaxEntries = 4096

// maxEntries is MaxEntries, which a test lowers.
var maxEntries = MaxEntries

// Selection picks what one node runs: a bundle, by file name without its extension.
type Selection struct {
	Bundle string
}

// Platform is one platform tree loaded for a selection.
type Platform struct {
	Hardware Hardware
	Topology Topology
	Bundle   Bundle
	// Bundles is every bundle of the tree by name, the selected one included, where the tree was loaded whole.
	Bundles map[string]Bundle
	// Unselected are the sets of the tree that no bundle uses, as controller/level, where the tree was loaded whole.
	Unselected  []string
	Divergences Divergences
	States      States
	Images      Images
	Placement   Placement
	// Layout is where the parts of the machine are, and what air and coolant pass; nil where the tree does not say.
	Layout *layoutfile.Machine
	// Physics is what the machine draws and how it warms, by the block of its hardware file; nil where that has none.
	Physics *physics.Device
	// Steps is the tree's firmware step graph, nil where it has none.
	Steps *Steps
	// Emulation is the emulation file of each controller that has one, by controller id; nil where the tree has none.
	Emulation map[string]*Emulation
	// PCI is the PCI layout of each computer that has one for the firmware versions of the bundle, by computer id.
	PCI map[string]*PCILayout
	// Sets is the set each controller runs, by controller id.
	Sets map[string]*Set
	// covered holds when the exposing controllers' captures were taken in the selected combination.
	covered bool
	// ipmi are the sets that serve IPMI, by controller and then by bundle.
	ipmi map[string]map[string]*Set
}

// ServesIPMI says whether controller serves IPMI over LAN at the selected bundle, or at any other where the tree was
// loaded whole.
func (p *Platform) ServesIPMI(controller string) bool { return len(p.ipmi[controller]) > 0 }

// IPMISets are the sets of controller that serve IPMI over LAN, by the name of the bundle that selects each: of every bundle
// where the tree was loaded whole, and else of the selected one.
func (p *Platform) IPMISets(controller string) map[string]*Set { return maps.Clone(p.ipmi[controller]) }

// UsersError is how the bundles of a tree that serve IPMI differ in whose its users are.
type UsersError struct{ bundles []string }

// Error is each of the bundles, by name, with what its family says.
func (e *UsersError) Error() string { return strings.Join(e.bundles, ", ") }

// IPMIUsers is whose the users of controller's IPMI are, as the profiles served at its bundles that serve IPMI say. Nothing says
// how a controller turns one form into the other as a node moves between two, so bundles that differ are a *UsersError. It is
// zero where none serves IPMI.
func (p *Platform) IPMIUsers(controller string, table profile.Table) (profile.IPMIUsers, error) {
	var users profile.IPMIUsers
	var said []string
	differ := false
	for _, b := range slices.Sorted(maps.Keys(p.ipmi[controller])) {
		key := profile.Key{Family: p.Topology.Controllers[controller].Family}
		if k := p.ipmi[controller][b].ReferenceKey; k != nil {
			key.Line, key.Channel, key.Version = k.Image.Line, k.Image.Channel, k.Image.Version
		}
		at, _ := table.Select(key)
		differ = differ || said != nil && at.IPMI.Users.V != users
		users = at.IPMI.Users.V
		said = append(said, b+" "+users.String())
	}
	if differ {
		return 0, &UsersError{said}
	}
	return users, nil
}

// Set is one selected controller set.
type Set struct {
	ID string // <controller>/<level>
	ControllerSet
	// CaptureSet is the set whose captures supply this set's templates, Captures what it lists, its primary first, and
	// ReferenceKey the key that set holds, which every one of them shows.
	CaptureSet   string
	Captures     []Capture
	ReferenceKey *Key
}

// Primary is the capture a start answers from when it names none.
func (s *Set) Primary() Capture { return s.Captures[0] }

// Exposing is the controller whose capture a start of the platform takes, and its set: the first, by id, that the node
// exposes on a network.
func (p *Platform) Exposing() (string, *Set) {
	for _, id := range slices.Sorted(maps.Keys(p.Topology.Controllers)) {
		if len(p.Topology.Controllers[id].Exposed) > 0 {
			return id, p.Sets[id]
		}
	}
	return "", nil
}

// Booting says whether the computer the controller's wiring powers has a boot progress, which a join's readiness
// waits on.
func (p *Platform) Booting(controller string) bool {
	return slices.Contains(p.Hardware.Statechart[p.Hardware.Wiring[controller].Power].Regions, statekey.BootProgress)
}
