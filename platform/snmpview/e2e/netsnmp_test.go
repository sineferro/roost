// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/platform/snmpview"
)

// failsafe ends what hangs. No test that passes waits for it.
const failsafe = time.Minute

const strip = ".1.3.6.1.4.1.32473.1.1"

// operator writes down what it does.
type operator struct {
	mu   sync.Mutex
	done []string
}

func (o *operator) Check([]snmpview.Act) error { return nil }

func (o *operator) Do(acts []snmpview.Act) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, a := range acts {
		o.done = append(o.done, a.After.String()+" "+a.Do+" "+string(a.Body))
	}
	return nil
}

func program(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		why := "there is no " + name + " of net-snmp in the PATH"
		if os.Getenv("ROOST_E2E") == "required" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
	return path
}

// serve serves the strip until the test ends, and returns its address.
func serve(t *testing.T, o *operator) string {
	t.Helper()
	text, err := os.ReadFile("../../../testing/roost/snmp/strip.yaml")
	if err != nil {
		t.Fatal(err)
	}
	read, err := snmpfile.Read(text, nil)
	if err != nil {
		t.Fatal(err)
	}
	table, err := snmpview.New(read)
	if err != nil {
		t.Fatal(err)
	}
	var document any
	if err := json.Unmarshal([]byte(`{"feed": {"watts": 70, "live": true}, "pdu": {
		"banks": [{"watts": 70, "amps": 0.5, "volts": 230, "breaker": {"load": 0.1, "open": false}}],
		"outlets": [{"on": true, "live": true, "watts": 70, "amps": 0.5, "bank": 1}, {"on": false, "live": false, "bank": 1}]
	}}`), &document); err != nil {
		t.Fatal(err)
	}
	a, err := snmp.New(snmp.Config{
		View: func() snmp.View {
			return table.View(snmpview.Thing{Name: "r1-a", Document: document, Operator: o,
				Cycle: 5 * time.Second})
		},
		Communities: []snmp.Community{{Name: "writes", Write: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx, socket) }()
	t.Cleanup(func() {
		cancel()
		if err := <-served; err != nil {
			t.Error(err)
		}
	})
	return socket.LocalAddr().String()
}

// run runs a program of net-snmp against the agent, with no MIBs and no file of the computer's configuration, and returns its
// lines.
func run(t *testing.T, name, address string, args ...string) ([]string, error) {
	t.Helper()
	path := program(t, name)
	ctx, cancel := context.WithTimeout(context.Background(), failsafe)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, append([]string{"-v2c", "-c", "writes", "-m", "", "-On", address}, args...)...)
	cmd.Env = append(os.Environ(), "SNMPCONFPATH="+t.TempDir(), "SNMP_PERSISTENT_DIR="+t.TempDir(), "MIBS=")
	out, err := cmd.CombinedOutput()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	// Some releases tell of each directory that they make for their own files.
	return slices.DeleteFunc(lines, func(line string) bool { return strings.HasPrefix(line, "Created directory: ") }), err
}

func TestWalk(t *testing.T) {
	address := serve(t, &operator{})
	for _, name := range []string{"snmpwalk", "snmpbulkwalk"} {
		got, err := run(t, name, address, ".1.3.6.1")
		if err != nil {
			t.Fatal(name, err, got)
		}
		// The walk says in a line of its own that it is past the end.
		got = slices.DeleteFunc(got, func(line string) bool { return strings.Contains(line, "No more variables") })
		// 4 of the system, 3 of the whole strip, 6 columns of the one bank, and 6 of one outlet with 4 of the other.
		if len(got) != 23 {
			t.Errorf("%s: %d lines: %q", name, len(got), got)
		}
		for _, line := range []string{
			`.1.3.6.1.2.1.1.5.0 = STRING: "r1-a"`,
			strip + ".1.1.0 = Gauge32: 70",
			strip + ".2.1.3.1 = Gauge32: 500",
			strip + ".3.1.6.2 = INTEGER: 2",
		} {
			if !slices.Contains(got, line) {
				t.Errorf("%s has no line %q: %q", name, line, got)
			}
		}
	}
}

func TestSet(t *testing.T) {
	o := &operator{}
	address := serve(t, o)
	if got, err := run(t, "snmpset", address, strip+".3.1.6.1", "i", "3"); err != nil {
		t.Fatal(err, got)
	}
	// The second binding is of no row, so that the first is not done either.
	got, err := run(t, "snmpset", address, strip+".3.1.6.2", "i", "1", strip+".3.1.6.9", "i", "1")
	if err == nil || !strings.Contains(strings.Join(got, "\n"), "noCreation") {
		t.Errorf("a SET of no row: %v, %q", err, got)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	want := []string{`0s feed-off {"of":"r1-a/1"}`, `5s feed-on {"of":"r1-a/1"}`}
	if !slices.Equal(o.done, want) {
		t.Errorf("done %q, want %q", o.done, want)
	}
}
