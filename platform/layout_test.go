// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

func TestLayoutFile(t *testing.T) {
	const body = "apiVersion: roost/v1\nkind: Layout\nfrom: invented\nsize: [440, 88, 700]\n" +
		"parts:\n  baseboard: {at: [0, 0, 100], size: [440, 80, 500]}\n  psu1: {at: [0, 0, 600], size: [80, 40, 100]}\n" +
		"air: {main: {past: [gpu1, psu1]}}\n"
	loaded, err := platform.LoadBundles(tree(map[string]string{"layout.yaml": body}), []string{"b1", "b2"})
	testkit.Must(t, err)
	for i, p := range loaded {
		if p.Layout == nil || len(p.Layout.Air) != 1 || p.Layout.Size != [3]float64{440, 88, 700} {
			t.Fatalf("the platform of bundle %d has the layout %+v", i+1, p.Layout)
		}
	}
	// The board that carries a part says where the part is.
	want := layoutfile.Placed{Name: "gpu1", On: "baseboard",
		Box: layoutfile.Box{At: [3]float64{0, 0, 100}, Size: [3]float64{440, 80, 500}}}
	if got := loaded[0].Layout.Parts[1]; got != want {
		t.Errorf("the part of a board is %+v, want %+v", got, want)
	}
	if p, err := platform.Load(tree(nil), b1); err != nil || p.Layout != nil {
		t.Errorf("a tree with no layout: %v", err)
	}
	_, err = platform.Load(tree(map[string]string{"layout.yaml": strings.Replace(body, "gpu1", "gpu2", 1)}), b1)
	if !errors.Is(err, platform.ErrMalformed) || err.Error() !=
		"platform: layout.yaml is not valid platform data: line 8: /air/main/past/0: "+
			"is not a valid layout: names what is no component of the hardware" {
		t.Errorf("a part that the hardware does not have: %v", err)
	}
}
