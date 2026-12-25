// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// Certificates holds the certificates that a client posts to a collection of them, such as those of a Secure Boot database.
type Certificates struct {
	// Collections are the collections that take them, each as the capture holds it.
	Collections []CertificateCollection `yaml:"collections"`
}

// CertificateCollection is one collection that takes certificates.
type CertificateCollection struct {
	// Collection is its path; `{system}` or `{manager}` may start it.
	Collection string `yaml:"collection"`
	// Most is the most certificates that it holds, the captured ones among them, 1 to 16.
	Most int `yaml:"most"`
	// Choice, where given, is a choice whose values are false and true, in that order, as `<part>.<choice>`: true is set as a
	// certificate is added, unless it is in effect or about to be, and false as the collection loses its last.
	Choice string `yaml:"choice,omitempty"`
	// Answer is what a certificate that is taken is answered with: `created`, a 201 with the certificate, or `task`, a 202 with
	// a Task that runs until the choice is in effect.
	Answer string `yaml:"answer,omitempty"`
}

// CertificateTask is the answer that is a Task.
const CertificateTask = "task"

var certificateAnswers = []string{"created", CertificateTask}

// maxCertificates is the most collections of certificates, and the most certificates of each.
const maxCertificates = 16

func (c *Certificates) check() error {
	if n := len(c.Collections); n == 0 || n > maxCertificates {
		return refuse(true, "/collections", "no collection, or more than 16")
	}
	seen := map[string]bool{}
	return fault.Each("collections", c.Collections, func(x CertificateCollection) error {
		twice := seen[x.Collection]
		seen[x.Collection] = true
		return cmp.Or(pathAt("/collection", x.Collection, true), refuse(twice, "/collection", repeated),
			refuse(x.Most < 1 || x.Most > maxCertificates, "/most", "not 1 to 16"),
			word("/answer", x.Answer, append([]string{""}, certificateAnswers...)),
			refuse(x.Answer == CertificateTask && x.Choice == "", "/answer", "a Task with no choice to wait for"))
	})
}

// checkCertificates requires the choice that a collection sets to be one between false and true of a part that the controller
// flashes, and a Task to be of a set that has a service of them.
func (h *Hardware) checkCertificates(controller string, c *Capabilities) error {
	if c.Certificates == nil {
		return nil
	}
	return fault.Under(fault.Each("collections", c.Certificates.Collections, func(x CertificateCollection) error {
		part, name, _ := strings.Cut(x.Choice, ".")
		values := h.Components[part].Choices[name].Values
		if x.Choice != "" && (!h.Wiring[controller].flashes(part) || !slices.Equal(values, []string{"false", "true"})) {
			return &fault.Error{Kind: ErrReference, At: "/choice",
				Why: "no choice of false and true, in that order, of a part that the controller flashes"}
		}
		return refuse(x.Answer == CertificateTask && c.FirmwareUpdate == nil, "/answer",
			"a Task of a set without firmware-update")
	}), "capabilities/certificates")
}
