// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
)

// Each is the JSON of the sealed plant with one text replaced, and the place that Decode refuses it at.
func TestDecodePlaces(t *testing.T) {
	p, err := testRoost(t).Plant("sealed", nil)
	if err != nil {
		t.Fatal(err)
	}
	data := string(asJSON(t, p))
	const unit = `"platform":"gpu-node","feeds":["power","power"],"load":`
	for name, c := range map[string]struct{ old, now, at string }{
		"a member that a plant does not have": {unit + "1", unit + `1,"lode":1`, "/units/d1~1node-1/lode: "},
		"a value of another type":             {unit + "1", unit + `"x"`, "/units/d1~1node-1/load: "},
		"what its parts do not come to":       {`"holds":"cold"`, `"holds":"hot"`, "/halls/sealed/room/physics/aisles/1/holds: "},
		"a unit that cannot be":               {unit + "1", unit + "2", "/units/d1~1node-1/load: "},
		"a loose unit that cannot be":         {`"stands":{`, `"stands":{"x y":{},`, "/stands/x y"},
		"a rack at no stand":                  {`"row":"row-1","number":1,`, `"row":"row-1","number":9,`, "/stands/n1/at: "},
		"a loop that serves nothing there is": {`"own/main"`, `"own/none"`, "/loops/own-loop/serves: "},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(data, c.old) {
				t.Fatalf("%q is not in the plant", c.old)
			}
			_, err := decode([]byte(strings.Replace(data, c.old, c.now, 1)))
			if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), ": "+c.at) {
				t.Errorf("%v, not at %q", err, c.at)
			}
		})
	}
}
