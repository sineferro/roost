// SPDX-License-Identifier: BSD-3-Clause

package statekey

import (
	"errors"
	"slices"
)

// ErrWord is a word of the other vocabulary: a surface's form where the machine's word belongs, a machine word
// where the surface's was captured, or a captured word the machine has none for. It quotes none of it.
var ErrWord = errors.New("statekey: a word of the wrong vocabulary")

// word is one word of the machine and the form a Redfish surface gives it.
type word struct{ machine, surface string }

// The words the surface spells otherwise than the machine does, by the key they are held at.
var (
	powerWords = []word{{PowerOff, "Off"}, {PoweringOn, "PoweringOn"}, {PowerOn, "On"},
		{PoweringOff, "PoweringOff"}}
	enablementWords = []word{{Once, "Once"}, {Continuous, "Continuous"}, {Disabled, "Disabled"}}
	progressWords   = []word{{BootNone, "None"}}
	healthWords     = []word{{HealthOK, "OK"}, {HealthWarning, "Warning"},
		{HealthCritical, "Critical"}}
)

// wordsAt are the words a key's values are mapped through, nil where the surface spells the machine's text itself:
// a power region but the node's, a boot request's enablement, a boot progress, whose other words pass through, and a
// health.
func wordsAt(k Key) []word {
	if k.Class() != RegionKey {
		return nil
	}
	switch {
	case k.Name() == PowerRegion && k.Owner() != Unit:
		return powerWords
	case k.Name() == BootEnabled:
		return enablementWords
	case k.Name() == BootProgress:
		return progressWords
	case isHealth(k.Name()):
		return healthWords
	}
	return nil
}

// isHealth says whether a region holds one of Healths.
func isHealth(region string) bool {
	return region == HealthRegion || region == KeptHealth || region == Condition || region == HealthRollup
}

// Rendered is the text a Redfish surface shows for w, the machine's text at k.
func Rendered(k Key, w string) string {
	if i := slices.IndexFunc(wordsAt(k), func(p word) bool { return p.machine == w }); i >= 0 {
		return wordsAt(k)[i].surface
	}
	return w
}

// MachineWord is the machine's word for literal, a captured surface's text at k. A key with no words of its own holds the
// literal as captured. Where it has, the literal must be the surface's form of one: the machine's own word, and a
// word of no form, are refused, except at a boot progress, where the words of no form pass through.
func MachineWord(k Key, literal string) (string, error) {
	words := wordsAt(k)
	if words == nil {
		return literal, nil
	}
	if i := slices.IndexFunc(words, func(p word) bool { return p.surface == literal }); i >= 0 {
		return words[i].machine, nil
	}
	if k.Name() == BootProgress && !slices.ContainsFunc(words, func(p word) bool { return p.machine == literal }) {
		return literal, nil
	}
	return "", ErrWord
}

// Own checks w is a word a machine may hold at k: no surface's form of one of its words.
func Own(k Key, w string) error {
	if slices.ContainsFunc(wordsAt(k), func(p word) bool { return p.surface == w }) {
		return ErrWord
	}
	return nil
}

// States are the states a key may hold, nil where it holds any text.
func States(k Key) []string {
	p := k.Parts()
	switch {
	case k == UnitPower:
		return UnitStates
	case p.Class != RegionKey:
		return nil
	case p.Name == PowerRegion:
		return PowerStates
	case p.Name == BootEnabled:
		return Enablements
	case isHealth(p.Name):
		return Healths
	}
	return nil
}
