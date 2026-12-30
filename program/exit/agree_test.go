// SPDX-License-Identifier: BSD-3-Clause

package exit

import (
	"errors"
	"testing"

	"github.com/sineferro/libhootl/cli/program"
)

// A script that calls these programs and those built on libhootl reads one set of exit codes.
func TestAgreesWithLibhootl(t *testing.T) {
	for want, c := range []struct {
		here  Kind
		there program.Code
	}{{OK, program.Done}, {Findings, program.Findings}, {Usage, program.Usage}, {Unreachable, program.Unreachable},
		{Policy, program.Refused}, {Internal, program.Internal}} {
		if int(c.here) != want || int(c.there) != want {
			t.Errorf("code %d is %d here and %d in libhootl", want, c.here, c.there)
		}
	}
	err := errors.New("without a code")
	if here, there := Code(err), int(program.CodeOf(err)); here != there {
		t.Errorf("an error without a code ends in %d here and in %d in libhootl", here, there)
	}
}
