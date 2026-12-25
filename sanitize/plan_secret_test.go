// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/identity"
)

// A secret is swept in every notation but the one that unescaping reads as the secret itself.
func TestSecretForms(t *testing.T) {
	for value, want := range map[string][]string{
		"hunter22":  {"hunter22", "aHVudGVyMjI="},
		`a "b/c%4`:  {`a "b/c%4`, `a \"b/c%4`, "YSAiYi9jJTQ=", `a+"b/c%4`},
		"p%41ss/w0": {"p%41ss/w0", "cCU0MXNzL3cw"},
	} {
		p := &plan{sw: &sweeper{}}
		p.secret(identity.Original{Class: identity.Secret, Value: value}, "r", false, nil)
		if !slices.Equal(p.sw.texts, want) {
			t.Errorf("%q is swept as %q, want %q", value, p.sw.texts, want)
		}
	}
}
