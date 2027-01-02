// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/program/commands"
	"github.com/sineferro/roost/program/exit"
)

// What no reader would take is not printed.
func TestPlantPastItsBytes(t *testing.T) {
	plant := func() (code int, out, errs string) {
		var stdout, stderr bytes.Buffer
		code = Main([]string{"roost", "plant", "sealed", "--json", "--roost", testRoost}, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	code, out, errs := plant()
	if _, err := plantfile.Decode(strings.NewReader(out)); code != 0 || err != nil {
		t.Fatalf("%d, %v, %s", code, err, errs)
	}
	t.Cleanup(commands.SetMaxPlantBytes(len(out)))
	if code, at, errs := plant(); code != 0 || at != out {
		t.Errorf("at the limit: %d, %s", code, errs)
	}
	commands.SetMaxPlantBytes(len(out) - 1)
	code, out, errs = plant()
	const says = "plants/sealed.yaml is not a valid plant: resolved, it is over"
	if code != int(exit.Policy) || out != "" || !strings.Contains(errs, says) {
		t.Errorf("past it: %d, %d bytes, %s", code, len(out), errs)
	}
}
