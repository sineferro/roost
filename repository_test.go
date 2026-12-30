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
