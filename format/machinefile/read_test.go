// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"fmt"
	"github.com/sineferro/roost/testing/testkit"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/machinefile"
)

// large is a machine file of a little over n bytes, of resources with bodies as a service has them.
func large(n int) []byte {
	b := []byte(machine + "resources:\n")
	for i := 0; len(b) < n; i++ {
		b = fmt.Appendf(b, "  - path: /redfish/v1/Things/%d\n    style: c\n    body:\n", i)
		b = fmt.Appendf(b, "      \"@odata.id\": /redfish/v1/Things/%d\n      \"@odata.type\": \"#Thing.v1_0_0.Thing\"\n", i)
		b = fmt.Appendf(b, "      Id: \"%d\"\n      Name: Synthetic thing %d\n", i, i)
		b = append(b, "      Description: A synthetic thing of the test\n"+
			"      Status: {State: Enabled, Health: OK}\n      Parts:\n"...)
		for j := range 16 {
			b = fmt.Appendf(b, "        - \"@odata.id\": /redfish/v1/Things/%d/Parts/%d\n", i, j)
		}
	}
	return b
}

func TestClone(t *testing.T) {
	m, err := machinefile.Read([]byte(skewed("{behind: 2s, spread: 1m}")))
	if err != nil {
		t.Fatal(err)
	}
	c := m.Clone()
	if !reflect.DeepEqual(c, m) {
		t.Fatalf("the copy is %+v, want %+v", c, m)
	}
	c.Styles["c"].Skew.Behind, c.Styles["other"] = 0, machinefile.AnswerStyle{}
	if s := m.Styles["c"].Skew; time.Duration(s.Behind) != 2*time.Second || len(m.Styles) != 1 {
		t.Errorf("an edit of the copy reached the machine: %+v", m.Styles)
	}
}

// A machine costs tens of times its bytes to read, not the kilobyte a node that writing its tree out again costs, nor a
// second parse.
func TestMachineReadCost(t *testing.T) {
	if machinefile.RaceDetector {
		t.Skip("the race detector's bookkeeping is counted with what the read allocates")
	}
	data := large(5 << 20)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := machinefile.Read(data)
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; err != nil || n > 32*uint64(len(data)) {
		t.Errorf("a machine of %d bytes: err %v after %d bytes, want nil within %d", len(data), err, n, 32*len(data))
	}
}

// A file dense with nodes, within the byte bound but past the node bound, is refused at the cost of a pass over its
// bytes, not of the hundreds of bytes a node its tree would take to build.
func TestMachineCountedFirst(t *testing.T) {
	if machinefile.RaceDetector {
		t.Skip("the race detector's bookkeeping is counted with what the read allocates")
	}
	for name, item := range map[string]string{"a list of numbers": "0,", "a mapping of keys left empty": "a,"} {
		open, end := "[", "0]"
		if item == "a," {
			open, end = "{", "a}"
		}
		head := machine + "resources:\n  - {path: /redfish/v1, style: c, body: {d: " + open
		data := []byte(head + strings.Repeat(item, (31<<20-len(head))/2) + end + "}}\n")
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := machinefile.Read(data)
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; !testkit.Says(fmt.Sprint(err), "takes the nodes over their limit") ||
			n > 1<<20 {
			t.Errorf("%s of %d bytes: %v after %d bytes, want refused for nodes within %d", name, len(data), err, n, 1<<20)
		}
	}
}
