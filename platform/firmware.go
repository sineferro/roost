// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
)

// FirmwareRule says which reset class realises a pending image of one firmware kind, how long a flash of it takes
// where the update's own time is not the one to use, and what a cut or a reset that reaches the part leaves while it
// is flashing: the other image kept (fallback, the default), the part answering as its recovery does with Recovery
// the version its active slot then reads, or the part dark. Recovery is given exactly when Interrupted is recovery.
type FirmwareRule struct {
	RealisedBy  string        `yaml:"realisedBy"`
	ApplyFor    time.Duration `yaml:"applyFor,omitempty"`
	Interrupted string        `yaml:"interrupted,omitempty"`
	Recovery    string        `yaml:"recovery,omitempty"`
}

// The outcomes a flash interrupted may leave.
const (
	Fallback = "fallback"
	Recovery = "recovery"
	Dark     = "dark"
)

// MaxApply is the longest a flash may take.
const MaxApply = time.Hour

const maxRecovery = 256

// Check says whether the rule's outcome keys are well formed.
func (r FirmwareRule) Check() bool { return r.check() == nil }

// ResetClasses are the resets that a rule's realisedBy may name, none for firmware that is active as it is written.
var ResetClasses = []string{"none", "host-reset", "dc-cycle", "ac-cycle", "controller-reset"}

func (r FirmwareRule) check() error {
	unfit := len(r.Recovery) > maxRecovery || !utf8.ValidString(r.Recovery) || strings.ContainsFunc(r.Recovery, unicode.IsControl)
	return cmp.Or(word("/realisedBy", r.RealisedBy, ResetClasses), refuse(r.ApplyFor < 0 || r.ApplyFor > MaxApply, "/applyFor",
		"outside 0s to an hour"),
		word("/interrupted", r.Interrupted, []string{"", Fallback, Recovery, Dark}),
		refuse(r.Interrupted != Recovery && r.Recovery != "", "/recovery", "given, where interrupted is not recovery"),
		refuse(r.Interrupted == Recovery && r.Recovery == "", "/recovery", "left out, where interrupted is recovery"),
		refuse(unfit, "/recovery", "over 256 bytes, or no printable text"))
}

// FirmwareRule is the rule of a component's firmware, the one for the component's kind and class, else for its kind, and
// whether h has one.
func (h *Hardware) FirmwareRule(component, firmware string) (FirmwareRule, bool) {
	c := h.Components[component]
	if r, ok := h.FirmwareRules[c.Kind+"/"+c.Class+"."+firmware]; ok && c.Class != "" {
		return r, true
	}
	r, ok := h.FirmwareRules[c.Kind+"."+firmware]
	return r, ok
}

// Steps says which bundle may follow which: a bundle's list is the bundles a move from it may take the node to, and a move
// to the bundle the node is at is always allowed. A tree with no steps lets every bundle follow every other. Refusal names
// the form, among those a set's firmware update states, that refuses an update the steps do not allow; it is given when
// a set of the tree takes updates, and only then.
type Steps struct {
	Header  `yaml:",inline"`
	Refusal string              `yaml:"refusal,omitempty"`
	Next    map[string][]string `yaml:"next"`
}

// Follows says whether a node at bundle from may be moved to bundle to. A nil Steps allows every move.
func (s *Steps) Follows(from, to string) bool {
	return s == nil || from == to || slices.Contains(s.Next[from], to)
}

// Images is the tree's catalogue of the firmware images an update service takes, each by the SHA-256 of its bytes, or of
// its first ones.
type Images struct {
	Header  `yaml:",inline"`
	Entries []ImageEntry `yaml:"images"`
}

// ImageEntry is one image: the versions it sets, by firmware key as a bundle's components give them, or the refusal it is
// refused with, by the name a controller set states. With a Size the digest is of the image's first Size bytes, and anything may
// follow them, as a text of a site's own does that is joined to an image to configure it.
type ImageEntry struct {
	SHA256 string            `yaml:"sha256"`
	Size   *int64            `yaml:"size,omitempty"`
	Sets   map[string]string `yaml:"sets,omitempty"`
	Refuse string            `yaml:"refuse,omitempty"`
}

const stepsFile = "firmware-steps.yaml"

// checkSteps holds each bundle's list to ids, none twice and none the bundle itself, and the refusal to a name.
func checkSteps(s *Steps) error {
	return refusedBy(stepsFile, cmp.Or(
		refuse(s.Refusal != "" && (!IsName(s.Refusal) || len(s.Refusal) > maxCapValue), "/refusal",
			"a refusal that is no name, or too long"),
		fault.Values("next", s.Next, func(from string, list []string) error {
			if !naming.Valid(from) {
				return refuse(true, "", "a bundle that is not an id")
			}
			for i, to := range list {
				if err := cmp.Or(refuse(!naming.Valid(to), "", "a bundle that is not an id"),
					refuse(to == from, "", "the bundle itself"),
					refuse(slices.Contains(list[:i], to), "", repeated)); err != nil {
					return fault.Below(err, "/"+strconv.Itoa(i))
				}
			}
			return nil
		})))
}

// maxImages is the most images a tree's catalogue holds.
const maxImages = 64

var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// checkImages holds the catalogue to its bounds: a digest given once, and each image setting versions of firmware the
// hardware has, or refused by a name.
func checkImages(c *Images, h *Hardware) error {
	const file = "images.yaml"
	if len(c.Entries) > maxImages {
		return refusal(file, ErrMalformed, "/images: more images than a tree holds, 64")
	}
	seen := map[string]bool{}
	for i, im := range c.Entries {
		at := "/images/" + strconv.Itoa(i)
		if err := cmp.Or(refuse(!digest.MatchString(im.SHA256), "/sha256", "a digest that is not 64 lower-case hex digits"),
			refuse(seen[im.SHA256], "/sha256", "the digest of another image"),
			refuse(im.Size != nil && (*im.Size <= 0 || *im.Size > maxImage), "/size", "outside 1 byte to 4 GiB"),
			refuse(len(im.Sets) == 0 && im.Refuse == "", "", "an image that sets nothing and is not refused"),
			refuse(len(im.Sets) > 0 && im.Refuse != "", "", "an image that both sets versions and is refused"),
			refuse(im.Refuse != "" && !IsName(im.Refuse), "/refuse", "a refusal that is no name"),
			refuse(len(im.Sets) > maxImages, "/sets", "more than 64 entries"),
			fault.Values("sets", im.Sets, func(_, v string) error { return refuse(!value(v), "", noValue) })); err != nil {
			return refusedBy(file, fault.Below(err, at))
		}
		seen[im.SHA256] = true
		for _, k := range slices.Sorted(maps.Keys(im.Sets)) {
			if !firmwareOf(h, k) {
				return refusal(file, ErrReference, at+"/sets/"+fault.Key(k)+": a version for no component's firmware")
			}
		}
	}
	return nil
}

// checkStepsBundles holds the steps of a tree to exactly its bundles: no key that is none, and no listed name that is none;
// each bundle's own list is held by its load.
func checkStepsBundles(s *Steps, bundles []string) error {
	if s == nil {
		return nil
	}
	for _, from := range slices.Sorted(maps.Keys(s.Next)) {
		at := "/next/" + from
		if !slices.Contains(bundles, from) {
			return refusal(stepsFile, ErrReference, at+": no bundle of the tree")
		}
		for i, to := range s.Next[from] {
			if !slices.Contains(bundles, to) {
				return refusal(stepsFile, ErrReference, at+"/"+strconv.Itoa(i)+": no bundle of the tree")
			}
		}
	}
	return nil
}

// checkStepsRefusal holds the firmware update of each of the selected sets to the steps' refusal: given where one takes
// updates, and stated by each that does.
func checkStepsRefusal(s *Steps, sets map[string]*Set) error {
	for _, set := range sets {
		fu := set.Capabilities.FirmwareUpdate
		if fu == nil {
			continue
		}
		if s.Refusal == "" {
			return refusal(stepsFile, ErrMalformed, "/refusal: left out, where a set takes firmware updates")
		}
		if _, stated := fu.Refusals[s.Refusal]; !stated {
			return refusal(stepsFile, ErrReference, "/refusal: a refusal that a set taking firmware updates does not state")
		}
	}
	return nil
}

// checkStepsRead holds the refusal of steps to a tree that has some set take updates: where none does, nothing reads it.
func checkStepsRead(pls []*Platform) error {
	if s := pls[0].Steps; s != nil && s.Refusal != "" && !slices.ContainsFunc(pls, func(p *Platform) bool {
		return slices.ContainsFunc(slices.Collect(maps.Values(p.Sets)), func(set *Set) bool {
			return set.Capabilities.FirmwareUpdate != nil
		})
	}) {
		return refusal(stepsFile, ErrMalformed, "/refusal: given, where no set takes firmware updates")
	}
	return nil
}

// firmwareOf reports whether "<kind>[/<class>].<firmware>" names a firmware of some component.
func firmwareOf(h *Hardware, key string) bool {
	part, fw, ok := strings.Cut(key, ".")
	kind, class, _ := strings.Cut(part, "/")
	return ok && slices.ContainsFunc(slices.Collect(maps.Values(h.Components)), func(c Component) bool {
		return c.Kind == kind && (class == "" || c.Class == class) && slices.Contains(c.Firmware, fw)
	})
}
