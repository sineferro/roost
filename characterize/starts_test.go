// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/admission"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/authortest"
)

// A program with no node still refuses a start whose stated row binds no place of the capture, and one that names no
// capture of the roost, in the words a check says them.
func TestBound(t *testing.T) {
	t.Parallel()
	dir := authortest.Roost(t, "plain", "cap")
	if _, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
		t.Fatal(err)
	}
	bound := func() error {
		r, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		return Bound(r, admission.Request{Platform: "scaf", Bundle: "b1",
			Capture: &admission.Capture{Sanitized: "cap"}})
	}
	if why := bound(); why != nil {
		t.Fatalf("the scaffolded tree is refused: %v", why)
	}
	set := filepath.Join(dir, "platforms/scaf/controllers/bmc")
	es, err := os.ReadDir(set)
	if err != nil || len(es) != 1 {
		t.Fatalf("the sets %v, %v, want one", es, err)
	}
	at := filepath.Join(set, es[0].Name())
	data, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	const row = "stated:\n  - {at: \"/redfish/v1/Systems/1#/NoSuchMember\", source: host.power}\n"
	if strings.Contains(string(data), "\nstated:\n") {
		data = []byte(strings.Replace(string(data), "stated:\n", row, 1))
	} else {
		data = append(data, row...)
	}
	if err := os.WriteFile(at, data, 0o600); err != nil {
		t.Fatal(err)
	}
	const want = "row 0 of controllers/bmc/"
	if why := bound(); why == nil || !strings.Contains(why.Error(), want) {
		t.Errorf("a row that binds nothing: %v, want it to name %q", why, want)
	}
}
