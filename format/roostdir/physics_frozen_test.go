// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"encoding/json"
	"testing"

	"github.com/sineferro/libhootl/testing/update"

	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/testing/testkit"
)

// What the platforms of the test roost come to stands still as the block gains keys. Zero values are left out of both sides, so
// that a new member which a platform does not use is no difference.
func TestPhysicsStandsStill(t *testing.T) {
	r, err := Open("../../testing/roost")
	testkit.Must(t, err)
	defer r.Close()
	names, err := r.treeNames()
	testkit.Must(t, err)
	all := map[string]any{}
	for _, name := range names {
		l, err := r.tree(name)
		testkit.Must(t, err)
		for i, p := range l.platforms {
			if p.Physics == nil {
				continue
			}
			data, err := json.Marshal(p.Physics)
			testkit.Must(t, err)
			var v any
			testkit.Must(t, json.Unmarshal(data, &v))
			if i > 0 && !equalJSON(t, all[name], stripped(v)) {
				t.Errorf("%s comes to other physics at another bundle", name)
			}
			all[name] = stripped(v)
		}
	}
	if len(all) < 2 {
		t.Fatalf("%d platforms with physics", len(all))
	}
	out, err := json.MarshalIndent(all, "", "  ")
	testkit.Must(t, err)
	if err := tagdump.Golden("testdata/physics.json", append(out, '\n'), update.Asked()); err != nil {
		t.Error(err)
	}
}

func equalJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	testkit.Must(t, err)
	y, err := json.Marshal(b)
	testkit.Must(t, err)
	return string(x) == string(y)
}

// stripped is v without the members that are zero or empty.
func stripped(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			switch x = stripped(x); x {
			case nil, false, 0.0, "":
				delete(v, k)
				continue
			}
			if m, ok := x.(map[string]any); ok && len(m) == 0 {
				delete(v, k)
				continue
			}
			if l, ok := x.([]any); ok && len(l) == 0 {
				delete(v, k)
				continue
			}
			v[k] = x
		}
		return v
	case []any:
		for i := range v {
			v[i] = stripped(v[i])
		}
		return v
	}
	return v
}
