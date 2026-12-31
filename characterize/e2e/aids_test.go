// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/program/cli"
	"github.com/sineferro/roost/program/commands"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

func request(extra ...func(*characterize.Request)) characterize.Request {
	r := characterize.Request{Capture: "cap", Platform: "scaf"}
	for _, f := range extra {
		f(&r)
	}
	return r
}

func writeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	at := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// written lists the files under the roost but its captures and families, relative to it.
func written(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !strings.HasPrefix(p, "captures") && !strings.HasPrefix(p, "families") {
			out = append(out, filepath.ToSlash(p))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// program runs the authoring aids as the program roost has them, which starts no node.
func program(args []string, stdout, stderr io.Writer) int {
	root := cli.New(config.Program{Name: "roost", Env: "ROOST_", Roost: "roost"}, "",
		[]cli.Tool{commands.Scaffold(), commands.Gaps(nil)}, nil)
	return cli.Run(context.Background(), root, args, strings.NewReader(""), stdout, stderr)
}

// With no node to start, the aids still write a tree that loads and propose what a capture shows; where a tree would list a
// capture, gaps --propose says that nothing was started on it, and names the program that does.
func TestAlone(t *testing.T) {
	t.Parallel()
	dir := authortest.Empty(t)
	model := machines.Replace("machines/plain.yaml", "      Name: System\n", "      Name: System\n      Model: S1\n")
	off := machines.Replace("machines/plain.yaml", "PLAIN-SYS-0001\n      PowerState: \"On\"",
		"PLAIN-SYS-0001\n      PowerState: \"Off\"")
	authortest.Probed(t, dir, machines.Crafted(t, model), "plain", "first")
	run := func(args ...string) (code int, stdout, stderr string) {
		var out, errs bytes.Buffer
		code = program(append(args, "--roost", dir), &out, &errs)
		return code, out.String(), errs.String()
	}
	if code, _, said := run("scaffold", "--capture", "first", "--platform", "scaf"); code != 0 {
		t.Fatalf("scaffold exited %d, saying %q", code, said)
	}
	if _, err := platform.Load(os.DirFS(filepath.Join(dir, "platforms/scaf")), platform.Selection{Bundle: "b1"}); err != nil {
		t.Errorf("the tree does not load: %v", err)
	}
	const note = "roost gaps: cap is proposed into a tree whose rows bind it, with no node started on it: " +
		"tyto roost gaps --propose does\n"
	if code, out, said := run("gaps", "--propose", "--capture", "first"); code != 1 || out == "" || strings.Contains(said, note) {
		t.Errorf("of the capture the tree lists, gaps --propose exited %d, saying %q, want proposals and no note", code, said)
	}
	authortest.CaptureOf(t, dir, machines.Crafted(t, off, model), "plain", "cap")
	if code, out, said := run("gaps", "--propose", "--capture", "cap"); code != 1 || out == "" ||
		!strings.HasPrefix(said, note) {
		t.Errorf("of another, gaps --propose exited %d, saying %q, want proposals and %q", code, said, note)
	}
}

// A capture that records no family the roost holds is read by neither aid until the family is tagged on it, and the tag
// leaves its report verifying.
func TestTaggedFamily(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-041", func(t *testing.T) {
		for name, c := range map[string]struct {
			recorded string
			want     error
		}{"none": {"", characterize.ErrNoFamily}, "a family the roost lacks": {"gone", characterize.ErrFamily}} {
			t.Run(name, func(t *testing.T) {
				dir := authortest.Empty(t)
				authortest.CaptureAs(t, dir, "relay", "cap", c.recorded)
				in := filepath.Join(dir, roostdir.SanitizedDir, "cap")
				_, err := characterize.Find(characterize.Request{Roost: dir, Capture: "cap"})
				if !errors.Is(err, c.want) {
					t.Errorf("before the tag: Find = %v, want %v", err, c.want)
				}
				inRoost := func(r *characterize.Request) { r.Roost = dir }
				if _, err := characterize.Scaffold(t.Context(), request(inRoost)); !errors.Is(err, c.want) {
					t.Errorf("before the tag: Scaffold = %v, want %v", err, c.want)
				}
				if err := capture.Tag(in, capture.Tags{Family: "relayed"}); err != nil {
					t.Fatalf("Tag = %v", err)
				}
				if _, err := sanitize.VerifyOutput(t.Context(), sanitize.Output{In: in, Roost: dir}); exit.Code(err) != 0 {
					t.Errorf("capture verify after the tag = %v (exit %d), want 0", err, exit.Code(err))
				}
				if g, err := characterize.Find(characterize.Request{Roost: dir, Capture: "cap"}); err != nil || len(g) != 1 {
					t.Errorf("after the tag: Find = %v, %v; want the capture's gaps", g, err)
				}
				if res, err := characterize.Scaffold(t.Context(), request(inRoost)); err != nil ||
					!slices.Contains(res.Files, "platforms/scaf/topology.yaml") {
					t.Errorf("after the tag: Scaffold = %v, %v; want the tree", res, err)
				}
			})
		}
		t.Run("a family shaped like an address is scanned as every member is, and the report no longer verifies",
			func(t *testing.T) {
				dir := authortest.Empty(t)
				authortest.CaptureAs(t, dir, "relay", "cap", "")
				in := filepath.Join(dir, roostdir.SanitizedDir, "cap")
				if err := capture.Tag(in, capture.Tags{Family: "10.0.0.1"}); err != nil {
					t.Fatalf("Tag = %v", err)
				}
				if _, err := sanitize.VerifyOutput(t.Context(), sanitize.Output{In: in, Roost: dir}); exit.Code(err) != 1 {
					t.Errorf("capture verify = %v (exit %d), want a finding", err, exit.Code(err))
				}
				_, err := characterize.Find(characterize.Request{Roost: dir, Capture: "cap"})
				if !errors.Is(err, characterize.ErrReport) {
					t.Errorf("Find = %v, want %v", err, characterize.ErrReport)
				}
			})
	})
}

// A relayed controller that answered is at the level its family's key reads from the capture. A capture whose relay's
// level the key does not read can be keyed by no tree, so the scaffold refuses it, as it refuses an image the key does not
// read, and writes nothing.
func TestScaffoldRelayLevel(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-043", func(t *testing.T) {
		const rule = "  relays: {satellite: {role: satmgr, pointer: /FirmwareVersion, pattern: '^SAT-(?P<version>L[0-9]+)$'}}\n"
		edited := func(t *testing.T, dir, file, old, new string) {
			t.Helper()
			data, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), old) {
				t.Fatalf("%s does not hold what the test changes", file)
			}
			writeFile(t, dir, file, strings.Replace(string(data), old, new, 1))
		}
		for _, c := range []struct{ name, new string }{
			{"a family whose key reads no level of the relay", ""},
			{"a family whose key does not cut the relay's level", strings.Replace(rule, "L[0-9]", "X[0-9]", 1)},
		} {
			t.Run(c.name+" is refused with nothing written", func(t *testing.T) {
				dir := authortest.Roost(t, "relay", "cap")
				edited(t, dir, "families/relayed.yaml", rule, c.new)
				before := written(t, dir)
				_, err := characterize.Scaffold(t.Context(), characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf"})
				if !errors.Is(err, characterize.ErrKey) {
					t.Errorf("Scaffold = %v, want %v", err, characterize.ErrKey)
				}
				if after := written(t, dir); !slices.Equal(before, after) {
					t.Errorf("the roost holds %v, and held %v before", after, before)
				}
			})
		}
	})
}

// A scaffold says of each relay it wrote whether its level is the one the capture's answer gives or a stand-in for a relay
// that answered nothing, on standard error beside the files it wrote.
func TestScaffoldSaysRelays(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-093", func(t *testing.T) {
		for _, c := range []struct {
			name string
			make func(t *testing.T, dir string)
			want characterize.Relayed
			line string
		}{
			{"a relay that answered", func(t *testing.T, dir string) { authortest.Capture(t, dir, "relay", "cap") },
				characterize.Relayed{ID: "satellite", Level: "L1"},
				"relay satellite at L1: the level its answer gives, as the family's key reads it"},
			{"a relay dark with the host off", func(t *testing.T, dir string) {
				authortest.CaptureOff(t, dir, machines.Own(t), "relay", "cap")
			}, characterize.Relayed{ID: "satellite", Level: "L1", Dark: true},
				"relay satellite at L1: a stand-in level, as it answered nothing"},
		} {
			t.Run(c.name, func(t *testing.T) {
				dir := authortest.Empty(t)
				c.make(t, dir)
				res, err := characterize.Scaffold(t.Context(), characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf"})
				if err != nil || !slices.Equal(res.Relays, []characterize.Relayed{c.want}) {
					t.Fatalf("Scaffold = %+v, %v, want the relay %+v", res, err, c.want)
				}
				var stdout, stderr bytes.Buffer
				code := program([]string{"scaffold", "--roost", dir, "--capture", "cap", "--platform", "again"},
					&stdout, &stderr)
				if code != 0 || stderr.String() != "roost scaffold: "+c.line+"\n" {
					t.Errorf("scaffold exited %d, saying %q, want %q", code, stderr.String(), c.line)
				}
			})
		}
	})
}

// A scaffold says of a system whose power state is neither on nor off that the tree does not bind it.
func TestScaffoldSaysAnUnboundSystem(t *testing.T) {
	t.Parallel()
	dir := authortest.Empty(t)
	authortest.CaptureOf(t, dir, machines.Crafted(t, authortest.PowerOf("PoweringOn")), "plain", "cap")
	var stdout, stderr bytes.Buffer
	code := program([]string{"scaffold", "--roost", dir, "--capture", "cap", "--platform", "scaf"}, &stdout, &stderr)
	want := "roost scaffold: the tree does not bind the power of /redfish/v1/Systems/1: its power state is neither On nor Off\n"
	if code != 0 || stderr.String() != want {
		t.Errorf("scaffold exited %d, saying %q, want %q", code, stderr.String(), want)
	}
}
