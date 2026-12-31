// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// StagedSettings takes the settings Resource holds at Attributes, the system's BIOS and its attributes where not
// given, through the settings object it links: Object names it, else it is the one linked below the system or the
// resource. LivePatch says whether a write of the current settings is staged or refused, Copy whether the settings
// object shows the changes alone or every setting, and ApplyOn whether they apply at the next POST or at once. Where the
// settings name an attribute registry the capture holds, it judges each write in place of Enumerations, and the setting's
// captured kind too, so a value either refuses is refused; a password reads back as null. Elsewhere each setting's
// captured kind and Enumerations do.
type StagedSettings struct {
	Resource   string `yaml:"resource"`
	Attributes string `yaml:"attributes"`
	Object     string `yaml:"object"`
	LivePatch  string `yaml:"livePatch"`
	Copy       string `yaml:"copy"`
	ApplyOn    string `yaml:"applyOn"`
	// Enumerations are the values each BIOS attribute takes where it is an enumeration, by the attribute's name: at most
	// 4096 attributes of 256 values each, a value of any length.
	Enumerations map[string][]string `yaml:"enumerations,omitempty"`
	// ApplyFailure is how an apply an operator fails shows, refused with `applyOn: immediate`; none where the set
	// states none.
	ApplyFailure *ApplyFailure `yaml:"applyFailure,omitempty"`
}

// ApplyFailure is an apply that fails: the ids of the messages it may show in the current settings'
// `@Redfish.Settings` `Messages`, and whether it leaves the staged settings kept or emptied.
type ApplyFailure struct {
	// Messages are the ids of the messages a failed apply may show, at most 8; an operator arms one by its id.
	Messages []string `yaml:"messages"`
	// Settings is `kept` where the staged settings outlive the failure and `emptied` where it empties them.
	Settings string `yaml:"settings"`
}

// applyLeaves are the ways a failed apply leaves the staged settings.
var applyLeaves = []string{"kept", "emptied"}

// The bounds on the BIOS enumerations of a set.
const (
	maxEnumerated = 4096
	maxValues     = 256
)

var (
	// storedKinds are the kinds of value a stored pointer is kept at: a JSON kind, or a list of texts.
	storedKinds = []string{"boolean", "number", "string", "strings"}
	// The positions of the staged settings' switches; "" takes the first.
	livePatches = []string{"", "stage", "refuse"}
	copies      = []string{"", "delta", "full"}
	applyOns    = []string{"", "next-post", "immediate"}
	// unstored are the properties stored settings never keep: a resource's identity, and a password, which is
	// written and never read back.
	unstored = []string{"Id", "Name", "Description", "Password"}
	// notSettings are the collections whose members hold no settings: accounts and sessions.
	notSettings = []string{"/redfish/v1/AccountService/Accounts", "/redfish/v1/SessionService/Sessions"}
)

func (s *StagedSettings) check() error {
	if err := cmp.Or(pathAt("/resource", s.Resource, false), pointerAt("/attributes", s.Attributes, false),
		pathAt("/object", s.Object, false), word("/livePatch", s.LivePatch, livePatches), word("/copy", s.Copy, copies),
		word("/applyOn", s.ApplyOn, applyOns), refuse(len(s.Enumerations) > maxEnumerated, "/enumerations",
			"more than 4096 attributes"),
		fault.Values("enumerations", s.Enumerations, func(name string, vals []string) error {
			if err := cmp.Or(refuse(name == "" || strings.Contains(name, "/"), "", "an attribute of no name, or of one with a /"),
				refuse(len(vals) == 0 || len(vals) > maxValues, "", "no value, or more than 256")); err != nil {
				return err
			}
			for i, v := range vals {
				if err := cmp.Or(refuse(v == "", "", "empty"), refuse(slices.Contains(vals[:i], v), "", repeated)); err != nil {
					return fault.Below(err, "/"+strconv.Itoa(i))
				}
			}
			return nil
		})); err != nil || s.ApplyFailure == nil {
		return err
	}
	a := s.ApplyFailure
	return fault.Under(cmp.Or(refuse(s.ApplyOn == "immediate", "", "given of settings applied at once, which no boot applies"),
		word("/settings", a.Settings, applyLeaves), refuse(len(a.Messages) == 0, "/messages", "no message"),
		messages("messages", a.Messages), once("messages", a.Messages)), "applyFailure")
}

// messages refuses a list at key of more messages than a task shows, or of one that is no id.
func messages(key string, ids []string) error {
	return list(key, ids, maxTaskMessages, func(m string) string { return unless(messageName.MatchString(m), noMessage) })
}

// StoredSettings keeps writes in the configuration store: every property at the top level of each resource but its
// annotations and identity, none within its objects, and each pointer wherever a captured body holds a value of its
// kind there. A resource is kept as far as DMTF's schema lets a client write it: a property that the schema marks as
// read-only, such as `/FirmwareVersion` of a `Manager`, refuses the write. If the machine takes a write of such a
// property, name it under `pointers`, which counts whatever the schema says.
type StoredSettings struct {
	Resources []string        `yaml:"resources"`
	Pointers  []StoredPointer `yaml:"pointers"`
}

// StoredPointer is a property kept wherever a captured body holds a value of its kind at it.
type StoredPointer struct {
	Pointer string `yaml:"pointer"`
	Kind    string `yaml:"kind"`
}

func (s *StoredSettings) check() error {
	return cmp.Or(refuse(len(s.Resources)+len(s.Pointers) == 0, "", "neither resources nor pointers"),
		list("resources", s.Resources, maxCapEntries, func(r string) string {
			return cmp.Or(unless(atPath(r), noPath), unless(!NotSettings(r), "an account or a session, which hold no settings"))
		}), refuse(len(s.Pointers) > maxCapEntries, "/pointers", "more than 64 items"),
		fault.Each("pointers", s.Pointers, func(p StoredPointer) error {
			return cmp.Or(pointerAt("/pointer", p.Pointer, true),
				refuse(Unstored(p.Pointer), "/pointer", "an annotation, an identity or a password, which is never kept"),
				word("/kind", p.Kind, storedKinds))
		}))
}

// Unstored says whether stored settings never keep the property at pointer: an annotation, an identity or a
// password.
func Unstored(pointer string) bool {
	tokens := strings.Split(pointer, "/")
	return strings.Contains(pointer, "@") || slices.Contains(unstored, tokens[len(tokens)-1])
}

// NotSettings says whether path is an account or a session, or a collection of them, which hold no settings.
func NotSettings(path string) bool {
	return slices.ContainsFunc(notSettings, func(c string) bool { return path == c || strings.HasPrefix(path, c+"/") })
}
