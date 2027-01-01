// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

// check is what the check of the roost at dir says of it, and what it read: it opens the roost once.
func check(dir string) (*roostdir.Checked, error) {
	r, err := roostdir.Open(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return r.Checked()
}

// checked is what check reads of the roost at dir, which must open.
func checked(t *testing.T, dir string) (*roostdir.Checked, error) {
	t.Helper()
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	return check(dir)
}

// checks is what the check of the roost at dir says of it: nil for a roost it takes.
func checks(dir string) error {
	_, err := check(dir)
	return err
}

// variantsOf is the variants of the machine name, as bundle and switches in a line each.
func variantsOf(t *testing.T, ch *roostdir.Checked, name string) []string {
	t.Helper()
	var out []string
	for _, s := range ch.Starts() {
		if s.Machine == name {
			out = append(out, fmt.Sprint(s.Bundle, s.On))
		}
	}
	return out
}

func TestChecked(t *testing.T) {
	// m1 is of a tree of the bundles b1 and b2 and has the switch s1 and the need relay; m2 has no tree.
	run := func(extra string) string {
		return scHead + extra + "steps:\n  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"a machine is checked in its default switches at every bundle of its tree", nil, []string{"b1[]", "b2[]"}},
		{"a start, a step, a parameter and a machine's own start name bundles the tree's starts already hold",
			map[string]string{
				"s.yaml": run("needs: [relay]\nstart: {bundle: b2}\nmachines: {m1: {start: {bundle: b1}}}\n"),
				"t.yaml": scHead + "needs: [relay]\nwith: {b: b2, n: 2}\nsteps:\n  - bundle: {bundle: b1}\n" +
					"  - bundle: {bundle: \"{b}\"}\n  - bundle: {bundle: \"b{n}\"}\n"},
			[]string{"b1[]", "b2[]"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ch, err := checked(t, scRoost(t, c.files))
			if err != nil {
				t.Fatal(err)
			}
			got := variantsOf(t, ch, "m1")
			if !slices.Equal(got, c.want) {
				t.Errorf("m1 is checked in %v, want %v", got, c.want)
			}
			if got := variantsOf(t, ch, "m2"); len(got) != 0 {
				t.Errorf("m2, with no platform tree, is checked in %v", got)
			}
		})
	}
	for _, c := range []struct{ name, body string }{
		{"a bundle no parameter gives",
			scHead + "needs: [relay]\nsteps:\n  - bundle: {bundle: \"{root}\"}\n"},
		{"a bundle a parameter names that the tree lacks",
			scHead + "needs: [relay]\nwith: {b: b9}\nsteps:\n  - bundle: {bundle: \"{b}\"}\n"},
		{"a bundle a machine's own parameter names that the tree lacks",
			scHead + "needs: [relay]\nwith: {b: b2}\nmachines: {m1: {with: {b: b9}}}\nsteps:\n" +
				"  - bundle: {bundle: \"{b}\"}\n"},
	} {
		t.Run(c.name+" is refused", func(t *testing.T) {
			if _, err := checked(t, scRoost(t, map[string]string{"s.yaml": c.body})); !errors.Is(err, roostdir.ErrNoBundle) {
				t.Errorf("Checked = %v, want the bundle refused", err)
			}
		})
	}
	t.Run("a roost that does not check is refused as Check refuses it", func(t *testing.T) {
		dir := scRoost(t, map[string]string{"s.yaml": run("needs: [relay]\nstart: {bundle: b3}\n")})
		_, err := checked(t, dir)
		want := checks(dir)
		if want == nil || err == nil || !testkit.Says(err.Error(), want.Error()) {
			t.Errorf("Checked = %v, Check = %v: want the same refusal", err, want)
		}
	})
}

func TestCheckedBounds(t *testing.T) {
	// m1 is checked in b1[] and b2[]: two variants in all.
	dir := scRoost(t, map[string]string{"s.yaml": scHead + "needs: [relay]\nstart: {bundle: b2}\nsteps:\n" +
		"  - session: {login: admin, requests: [{method: GET, path: /redfish/v1}]}\n"})
	for _, c := range []struct {
		name  string
		bound int
		taken bool
	}{{"the variants of all the machines, at the bound, are taken", 2, true}, {"one past the bound they are refused", 1, false}} {
		t.Run(c.name, func(t *testing.T) {
			defer roostdir.SetMaxVariants(c.bound)()
			_, err := checked(t, dir)
			switch {
			case c.taken && err != nil:
				t.Errorf("%d variants: %v", c.bound, err)
			case !c.taken && (!errors.Is(err, roostdir.ErrVariants) ||
				err.Error() != "roost: machines hold more variants than a check takes"):
				t.Errorf("2 variants over a bound of %d: %v, want them refused", c.bound, err)
			}
		})
	}
	t.Run("the captures that start a machine beside its bundles are bounded too", func(t *testing.T) {
		dir := relayed(t, "[{machine: m1}, {sanitized: cap, unit: u1}, {sanitized: more, unit: u2}]", nil)
		for bound, want := range map[int]error{2: nil, 1: roostdir.ErrVariants} {
			restore := roostdir.SetMaxVariants(bound)
			_, err := checked(t, dir)
			restore()
			if !errors.Is(err, want) {
				t.Errorf("one bundle and two captures at a bound of %d: %v, want %v", bound, err, want)
			}
		}
	})
}

// least is the fewest bytes of budget with which ok holds, found by halving; ok holds with more bytes whenever it holds
// with fewer.
func least(t *testing.T, ok func() bool) int {
	t.Helper()
	with := func(n int) bool {
		defer roostdir.SetPlatformBytes(n)()
		return ok()
	}
	lo, hi := 0, 1<<24
	if !with(hi) {
		t.Fatal("no budget takes it")
	}
	for hi-lo > 1 {
		if mid := (lo + hi) / 2; with(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// filesUnder is the bytes of every regular file under dir.
func filesUnder(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		n += int(info.Size())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPlatformBudget(t *testing.T) {
	dir := scRoost(t, nil)
	t.Run("each platform tree is read once for the check and the platforms it hands out", func(t *testing.T) {
		one := least(t, func() bool { _, err := checked(t, dir); return err == nil })
		// A file read twice would take twice as much; the few bytes short are those a decoder stops before.
		if all := filesUnder(t, filepath.Join(dir, "platforms")); one > all || one < all-8 {
			t.Errorf("a check takes %d bytes of budget, the tree's files hold %d", one, all)
		}
		defer roostdir.SetPlatformBytes(one)()
		r, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, err := r.Checked(); err != nil {
			t.Fatalf("a check at the budget: %v", err)
		}
		for _, b := range []string{"b1", "b2", "b1", "b2"} {
			if pl, err := r.Platform("p1", b); err != nil || pl == nil {
				t.Errorf("no platform p1 at %s after the check spent the budget: %v", b, err)
			}
		}
		// The capabilities a tree gives are read with it, once and within the budget, whatever its bundles.
		r2, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r2.Close()
		if _, err := r2.Capabilities("p1"); err != nil {
			t.Errorf("the capabilities at the budget: %v", err)
		}
		if _, err := r2.Checked(); err != nil {
			t.Errorf("a check after the capabilities, at the budget: %v", err)
		}
		roostdir.SetPlatformBytes(one - 1)
		const spent = "roost: platforms take the roost over the bytes a check reads"
		if _, err := checked(t, dir); err == nil || !testkit.Says(err.Error(), spent) {
			t.Errorf("a check one byte short: %v, want the budget spent", err)
		}
		r3, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r3.Close()
		if _, err := r3.Capabilities("p1"); err == nil || !testkit.Says(err.Error(), spent) {
			t.Errorf("the capabilities one byte short: %v, want the budget spent", err)
		}
	})
	t.Run("the trees of one roost spend one budget between them", func(t *testing.T) {
		two := scRoost(t, nil)
		copyTree := func(from, to string) {
			at := func(name string) string { return filepath.Join(two, "platforms", name) }
			if err := os.CopyFS(at(to), os.DirFS(at(from))); err != nil {
				t.Fatal(err)
			}
		}
		copyTree("p1", "p2")
		m2 := filepath.Join(two, "platforms", "p2", "controllers", "ctl", "L1.yaml")
		body, err := os.ReadFile(m2)
		if err != nil {
			t.Fatal(err)
		}
		write(t, m2, strings.Replace(string(body), "machine: m1", "machine: m3", 1))
		write(t, filepath.Join(two, "machines", "m3.yaml"), strings.Replace(root, "plain", "dmtf", 1)+"platform: p2\n")
		one := least(t, func() bool { _, err := checked(t, dir); return err == nil })
		both := least(t, func() bool { _, err := checked(t, two); return err == nil })
		if both != 2*one {
			t.Errorf("two trees take %d bytes, one takes %d", both, one)
		}
	})
	t.Run("a tree or a bundle the roost lacks is none", func(t *testing.T) {
		r, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for _, c := range [][2]string{{"absent", "b1"}, {"p1", "absent"}, {"", ""}} {
			if pl, err := r.Platform(c[0], c[1]); err == nil || pl != nil {
				t.Errorf("Platform(%q, %q) = %v, %v", c[0], c[1], pl, err)
			}
		}
	})
	t.Run("a platform is read once however many starts ask, and a tree over the budget is refused", func(t *testing.T) {
		one := least(t, func() bool { _, err := checked(t, dir); return err == nil })
		defer roostdir.SetPlatformBytes(one)()
		r, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for range 5 {
			if _, err := r.Platform("p1", "b1"); err != nil {
				t.Fatalf("Platform at the budget, asked again: %v", err)
			}
		}
		roostdir.SetPlatformBytes(one - 1)
		short, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer short.Close()
		if _, err := short.Platform("p1", "b1"); !errors.Is(err, roostdir.ErrBytes) {
			t.Errorf("Platform one byte short of the tree: %v, want the budget spent", err)
		}
	})
}

// The variants a check takes of the test roost: each machine at every bundle of its tree in its default switches, and
// what its scenarios start it on.
func TestCheckedTestRoost(t *testing.T) {
	t.Parallel()
	ch, err := checked(t, filepath.Join("..", "..", "testing", "roost"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range ch.Starts() {
		got = append(got, l.Machine+" "+fmt.Sprint(l.Bundle, l.On))
	}
	want := []string{"boot b1[]", "cdu b1[]", "counted b1[]", "desync b1[]", "enumerated b1[]", "gpu-node b1[]",
		"host b1[]", "integrity b1[]", "integrity b2[]", "kept-target b1[]", "leaf b1[]", "levels b1[]", "levels b2[l2]",
		"levels b3[l2]", "limits b1[]", "liquid-tray b1[]",
		"media b1[]", "media b2[]", "pair b1[]", "pair b2[dark-far]", "refuse b1[]", "relay b1[]",
		"riser b1[]", "riser-default b1[]", "sealed-cdu b1[]", "sealed-leaf b1[]",
		"stage b1[]", "stepped b1[]", "stepped b2[]", "stepped b3[]", "stored b1[]",
		"surface b1[]", "update b1[]", "uplevels b1[]", "uplevels b2[l2]", "uplevels b3[l3]"}
	if !slices.Equal(got, want) {
		t.Errorf("the test roost's variants are\n%q\nwant\n%q", got, want)
	}
}

// relayed is the roost of the machine m1 on the tree p1, whose controller ctl lists captures and reaches sat, which has two
// levels: b1 is a bundle with sat at L1. files are written over it.
func relayed(t *testing.T, captures string, files map[string]string) string {
	t.Helper()
	const set = "apiVersion: roost/v1\nkind: ControllerSet\n"
	edits := map[string]string{
		"topology.yaml": "apiVersion: roost/v1\nkind: Topology\ncontrollers:\n" +
			"  ctl: {family: plain, exposed: [oob], levels: [L1]}\n  sat: {exposed: [], levels: [L1, L2]}\n" +
			"joins:\n  - {from: ctl, to: sat, mode: redirect, readiness: always}\n",
		"hardware.yaml":           "apiVersion: roost/v1\nkind: Hardware\nsku: synth\nwiring: {ctl: {}, sat: {}}\n",
		"bundles/b1.yaml":         satAt("L1"),
		"controllers/ctl/L1.yaml": set + "captures: " + captures + "\n",
		"controllers/sat/L1.yaml": set + "capturedIn: ctl/L1\n",
		"controllers/sat/L2.yaml": set + "templatesFrom: sat/L1\n",
	}
	maps.Copy(edits, files)
	all := platformAt("p1", edits)
	all["families/plain.yaml"] = "apiVersion: roost/v1\nkind: Family\nbaseline: dmtf\n"
	return made(t, all)
}

// satAt is a bundle of relayed's tree with sat at level.
func satAt(level string) string {
	return "apiVersion: roost/v1\nkind: Bundle\ncontrollers: {ctl: L1, sat: " + level + "}\n"
}

// Every state a tree declares is named by a capture of it.
func TestCheckedStates(t *testing.T) {
	t.Run("T-MODEL-308", func(t *testing.T) {
		const named = "[{machine: m1}, {sanitized: cap, states: [s1]}]"
		for _, c := range []struct {
			name, captures, declared string
			want                     error
		}{
			{"a state declared and named", named, "  s1: {what: a state}\n", nil},
			{"a state declared and named by none", "[{machine: m1}]", "  s1: {what: a state}\n", roostdir.ErrUnusedState},
			{"a state declared beside the one named", named, "  s1: {what: a state}\n  s2: {what: a state}\n",
				roostdir.ErrUnusedState},
		} {
			t.Run(c.name, func(t *testing.T) {
				_, err := checked(t, relayed(t, c.captures, map[string]string{
					"states.yaml": "apiVersion: roost/v1\nkind: States\nentries:\n" + c.declared}))
				if !errors.Is(err, c.want) || err != nil && !strings.Contains(err.Error(), "platforms/p1/states.yaml") {
					t.Errorf("Checked = %v, want %v at the states file", err, c.want)
				}
			})
		}
	})
}

// Each capture a set lists, the primary among them, shows levels that some bundle of the tree is at.
func TestCheckedLevels(t *testing.T) {
	t.Run("T-MODEL-309", func(t *testing.T) {
		const primary = "[{machine: m1, levels: {sat: L1}}]"
		const beside = "[{machine: m1, levels: {sat: L1}}, {sanitized: cap, levels: {sat: L2}, unit: u1}]"
		for _, c := range []struct {
			name, captures string
			files          map[string]string
			want           error
			at             string
		}{
			{"an entry no bundle agrees with", beside, nil, roostdir.ErrUnreachable, "/captures/1"},
			{"the same entry, a bundle that agrees", beside, map[string]string{"bundles/b2.yaml": satAt("L2")}, nil, ""},
			{"a primary no bundle agrees with", primary, map[string]string{"bundles/b1.yaml": satAt("L2")},
				roostdir.ErrUnreachable, "/captures/0"},
			{"the same primary, a bundle that agrees", primary,
				map[string]string{"bundles/b1.yaml": satAt("L2"), "bundles/b2.yaml": satAt("L1")}, nil, ""},
		} {
			t.Run(c.name, func(t *testing.T) {
				_, err := checked(t, relayed(t, c.captures, c.files))
				if !errors.Is(err, c.want) || err != nil &&
					(!strings.Contains(err.Error(), "platforms/p1 ") || !strings.HasSuffix(err.Error(), ": "+c.at)) {
					t.Errorf("Checked = %v, want %v at %s of the tree", err, c.want, c.at)
				}
			})
		}
	})
}

// A capture listed in a set starts on the first bundle, by name, at the levels it shows whose exposing set takes its
// templates from that set, as a check starts it: one that selects a stand-in of the set among them, and none for a
// capture listed in the stand-in, which takes them from the set.
func TestStarting(t *testing.T) {
	t.Run("T-ROOST-120", func(t *testing.T) {
		tree := t.TempDir()
		if err := os.CopyFS(tree, os.DirFS("../../testing/roost/platforms/media")); err != nil {
			t.Fatal(err)
		}
		for from, to := range map[string]string{"b2": "a", "b1": "b"} {
			bundles := filepath.Join(tree, "bundles")
			if err := os.Rename(filepath.Join(bundles, from+".yaml"), filepath.Join(bundles, to+".yaml")); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []struct {
			holder string
			levels map[string]string
			want   string
		}{
			{"bmc/L1", nil, "a"},
			{"bmc/L2", nil, ""},
			{"bmc/L1", map[string]string{"bmc": "L1"}, "b"},
			{"bmc/L1", map[string]string{"bmc": "L3"}, ""},
		} {
			got, err := roostdir.Starting(os.DirFS(tree), c.holder, platform.Capture{Sanitized: "cap", Levels: c.levels})
			if err != nil || got != c.want {
				t.Errorf("Starting %s at %v = %q, %v; want %q", c.holder, c.levels, got, err, c.want)
			}
		}
		if _, err := roostdir.Starting(os.DirFS(t.TempDir()), "bmc/L1", platform.Capture{Sanitized: "cap"}); err == nil {
			t.Error("Starting on no tree, want it refused")
		}
	})
}

// A family that limits a suite, in its defaults or for an image, and does not say whether logins are held to the limit is a
// notice and no refusal.
func TestSuiteLimitNotice(t *testing.T) {
	const head = "apiVersion: roost/v1\nkind: Family\nbaseline: dmtf\n"
	const suites = "ipmi: {cipherSuites: {value: [{id: 3}, {id: 17, limit: operator}], from: manual}"
	const keyed = "roles: {fw: /redfish/v1/Fw, sys: /redfish/v1/S, ch: /redfish/v1/C}\n" +
		"key: {image: {role: fw, pointer: /V, pattern: '^(?P<line>g)-(?P<channel>c)-(?P<version>l)$'}, " +
		"model: {role: sys, pointer: /M}, board: {role: ch, pointer: /M}}\n"
	ch, err := check(made(t, map[string]string{
		"families/held.yaml":   head + "defaults:\n  " + suites + ", suiteLimits: {value: true, from: manual}}\n",
		"families/image.yaml":  head + keyed + "images: [{line: g, channel: c, version: l, profile: {" + suites + "}}}]\n",
		"families/plain.yaml":  head + "defaults:\n  ipmi: {cipherSuites: {value: [{id: 3}], from: manual}}\n",
		"families/told.yaml":   head + "defaults:\n  " + suites + "}\n",
		"families/waived.yaml": head + "defaults:\n  " + suites + ", suiteLimits: {value: false, from: manual}}\n",
	}))
	if err != nil {
		t.Fatalf("Check = %v, want the roost taken", err)
	}
	const says = ".yaml limits a cipher suite and leaves out suiteLimits, so no login is held to the limit"
	if got, want := ch.Notices(), []string{"families/image" + says, "families/told" + says}; !slices.Equal(got, want) {
		t.Errorf("Notices = %q, want %q", got, want)
	}
}

// A directory at the roost's top that the format does not have is a notice, since a kind's name misspelled would else hide
// all that is in it. What the format has, what other programs keep in a roost, a file and a dotfile are none.
func TestStrayDirectoryNotice(t *testing.T) {
	stray := map[string]string{"scenario/s.yaml": "x", "site/s.yaml": "x", "machine/m.yaml": "x", "not a name/x": "x",
		"HUNTER2 too/x": "x"}
	for _, held := range []string{"README.md", ".git/HEAD", "captures/raw/x/y", "waivers/lab1.jsonl",
		"networks/n.yaml", "sites/s.yaml"} {
		stray[held] = "x"
	}
	ch, err := check(made(t, stray))
	if err != nil {
		t.Fatalf("Check = %v, want the roost taken", err)
	}
	want := []string{"a directory at the roost's top is none that a roost has, so nothing in it was checked",
		"machine is no directory that a roost has, so nothing in it was checked",
		"scenario is no directory that a roost has, so nothing in it was checked",
		"site is no directory that a roost has, so nothing in it was checked"}
	if got := ch.Notices(); !slices.Equal(got, want) {
		t.Errorf("Notices = %q, want %q", got, want)
	}
	t.Run("a symbolic link is one, but for one to a file of the roost", func(t *testing.T) {
		dir := made(t, map[string]string{"README.md": "x", ".kept/s.yaml": "x"})
		for name, to := range map[string]string{"scenario": ".kept", "machine": "gone", "platform": t.TempDir(),
			"NOTES.md": "README.md", "waivers": ".kept", "networks": ".kept"} {
			testkit.Must(t, os.Symlink(to, filepath.Join(dir, name)))
		}
		ch, err := check(dir)
		if err != nil {
			t.Fatalf("Check = %v, want the roost taken", err)
		}
		const says = " is no directory that a roost has, so nothing in it was checked"
		if got, want := ch.Notices(), []string{"machine" + says, "platform" + says, "scenario" + says}; !slices.Equal(got, want) {
			t.Errorf("Notices = %q, want %q", got, want)
		}
	})
	t.Run("a top too full to look through is a notice too", func(t *testing.T) {
		defer roostdir.SetMaxTop(2)()
		ch, err := check(made(t, map[string]string{"scenario/s.yaml": "x"}))
		if err != nil {
			t.Fatalf("Check = %v, want the roost taken", err)
		}
		want := []string{"the roost's top was not looked through for directories that no roost has"}
		if got := ch.Notices(); !slices.Equal(got, want) {
			t.Errorf("Notices = %q, want %q", got, want)
		}
	})
}
