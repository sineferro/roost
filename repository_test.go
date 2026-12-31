// SPDX-License-Identifier: BSD-3-Clause

package roost_test

import (
	"testing"

	"github.com/sineferro/libhootl/testing/repocheck"
)

func TestRepository(t *testing.T) {
	r := repocheck.Open(t, ".")
	r.SPDX(t, "BSD-3-Clause")
	r.Links(t)
	r.Reached(t)
	r.Plain(t)
}

// make check runs every step of CI, but for these.
func TestWorkflows(t *testing.T) {
	repocheck.Open(t, ".").Workflows(t, repocheck.Workflows{
		Skip: map[string]string{
			"container.yml":   "it only publishes the image of a release",
			"integration.yml": "it needs checkouts of tyto and parliament",
			"release.yml":     "it only publishes a release",
		},
		Except: map[string]string{
			"make test-container": "it needs containers",
		},
		RollUp: "verdict",
	})
}
