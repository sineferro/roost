// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// Attestation measures each part it names from the machine. The part's integrity resource shows measurements that follow
// the part's active firmware and identity: as captured while both are as the node started, and drawn from them
// otherwise. A symptom an operator arms on the part shows in the forms its entries of Shows state, beside what the
// symptom does to the measurements and the certificate. An integrity resource it does not name is served as captured.
type Attestation struct {
	// Parts are the parts measured, at most 64.
	Parts []AttestedPart `yaml:"parts"`
}

// AttestedPart is one part measured: its id in the hardware, the integrity resource its measurements are reported in,
// and the values each symptom shows while it stands.
type AttestedPart struct {
	// Part is the part's id in the hardware model.
	Part string `yaml:"part"`
	// Integrity is the path of the integrity resource its measurements are reported in, which no other part names.
	Integrity string `yaml:"integrity"`
	// Shows are the values each symptom shows while it stands, at most 64.
	Shows []SymptomForm `yaml:"shows,omitempty"`
}

// SymptomForm is a text value one symptom shows at a place, path#pointer, while it stands on the part.
type SymptomForm struct {
	// Symptom is the symptom the form shows for.
	Symptom string `yaml:"symptom"`
	// At is the place it shows at, as path#pointer.
	At string `yaml:"at"`
	// Value is the text it shows there.
	Value string `yaml:"value"`
}

// The symptoms an operator arms on a part: measurements its images do not give, its certificate missing, and the part
// running its recovery image.
const (
	SymptomMismatch           = "mismatch"
	SymptomMissingCertificate = "missing-certificate"
	SymptomRecovery           = "recovery"
)

// Symptoms are the symptoms an operator arms on a part, in the order a later one's form wins at a place two show.
var Symptoms = []string{SymptomMismatch, SymptomMissingCertificate, SymptomRecovery}

func (a *Attestation) check() error {
	if n := len(a.Parts); n == 0 || n > maxCapEntries {
		return refuse(true, "/parts", "no part, or more than 64")
	}
	parts, paths := map[string]bool{}, map[string]bool{}
	return fault.Each("parts", a.Parts, func(p AttestedPart) error {
		err := cmp.Or(refuse(!IsName(p.Part), "/part", noID), pathAt("/integrity", p.Integrity, true),
			refuse(parts[p.Part], "/part", repeated), refuse(paths[p.Integrity], "/integrity", repeated),
			refuse(len(p.Shows) > maxCapEntries, "/shows", "more than 64 items"),
			fault.Each("shows", p.Shows, func(f SymptomForm) error {
				return cmp.Or(word("/symptom", f.Symptom, Symptoms), refuse(!atPlace(f.At), "/at", errNoPlace.Error()),
					refuse(!value(f.Value), "/value", noValue))
			}))
		parts[p.Part], paths[p.Integrity] = true, true
		return err
	})
}

// atPlace says whether at is the place of a member, in a resource that may start {system} or {manager}.
func atPlace(at string) bool {
	p, member, ok := strings.Cut(at, "#")
	return ok && atPath(p) && atPointer(member)
}
