// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/sineferro/roost/platform"
)

// divergence is a divergences file whose one entry's where is the text given.
func divergence(where string) map[string]string {
	return map[string]string{"divergences.yaml": "apiVersion: roost/v1\nkind: Divergences\nentries:\n" +
		"  dv-0: {path: " + where + ", what: y, from: provisional}\n"}
}

func TestTreeIsStrict(t *testing.T) {
	if _, err := platform.Load(tree(divergence("x")), b1); err != nil {
		t.Errorf("Load = %v, want a plain entry taken", err)
	}
	for says, where := range map[string]string{"an anchor": "&p x", "an alias": "[&p x, *p]", "a tag": "!p x",
		"a key twice": "x, what: z"} {
		_, err := platform.Load(tree(divergence(where)), b1)
		if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), "divergences.yaml") ||
			!strings.Contains(err.Error(), says) {
			t.Errorf("Load = %v, want divergences.yaml refused for %s", err, says)
		}
	}
}

// The document holds the mapping, its entries and the entry's mapping, so where's value lies at depth 4 and the
// innermost of n sequences around a scalar puts that scalar at depth 4+n.
func TestTreeDepth(t *testing.T) {
	nested := func(n int) string { return strings.Repeat("[", n) + "x" + strings.Repeat("]", n) }
	_, err := platform.Load(tree(divergence(nested(60))), b1)
	if !errors.Is(err, platform.ErrMalformed) || errors.Is(err, platform.ErrTooLarge) {
		t.Errorf("at depth 64: Load = %v, want it read and refused only for its type", err)
	}
	_, err = platform.Load(tree(divergence(nested(61))), b1)
	if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "deep") {
		t.Errorf("at depth 65: Load = %v, want it refused as too deep", err)
	}
}

// A tree file is held to a machine file's bounds: 32 MiB, and 2 Mi nodes counted before it is parsed, each file alone
// and the tree's in all.
func TestFileBound(t *testing.T) {
	// The padding is comment lines of 1 KiB, as one line of megabytes takes the parser seconds.
	padded := func(n int) map[string]string {
		d := divergence("x")["divergences.yaml"]
		line := "#" + strings.Repeat("x", 1<<10-2) + "\n"
		pad := strings.Repeat(line, (n-len(d))/len(line))
		return map[string]string{"divergences.yaml": d + pad + "#" + strings.Repeat("x", n-len(d)-len(pad)-2) + "\n"}
	}
	if _, err := platform.Load(tree(padded(32<<20)), b1); err != nil {
		t.Errorf("Load = %v for a file of 32 MiB", err)
	}
	_, err := platform.Load(tree(padded(32<<20+1)), b1)
	if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "divergences.yaml") {
		t.Errorf("Load = %v, want a file of 32 MiB and a byte refused as too large", err)
	}
	// Each entry's where is a list of 16 Ki numbers, which the count before the parse takes as two nodes each, for the
	// number and the comma.
	nodes := func(entries int) map[string]string {
		var b strings.Builder
		b.WriteString("apiVersion: roost/v1\nkind: Divergences\nentries:\n")
		for i := range entries {
			fmt.Fprintf(&b, "  dv-%d: {path: [%s0], what: y, from: provisional}\n", i, strings.Repeat("0,", 16<<10-1))
		}
		return map[string]string{"divergences.yaml": b.String()}
	}
	_, err = platform.Load(tree(nodes(48)), b1)
	if !errors.Is(err, platform.ErrMalformed) || errors.Is(err, platform.ErrTooLarge) {
		t.Errorf("Load = %v, want a file of 48 lists of 16 Ki numbers read, and refused only for its type", err)
	}
	_, err = platform.Load(tree(nodes(72)), b1)
	if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "nodes") {
		t.Errorf("Load = %v, want a file of 72 lists of 16 Ki numbers refused as too many nodes", err)
	}
	// The tree's nodes are counted in all, past each file's.
	defer platform.SetLimits(32<<20, 256<<20, 1024, 32<<10, 512<<10)()
	_, err = platform.Load(tree(nodes(48)), b1)
	if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "nodes") {
		t.Errorf("Load = %v, want a file within its own bound refused where the tree's nodes are spent", err)
	}
	// The tree's nodes left are counted before the file is parsed: a file past them is refused before the parser could
	// find its broken end.
	broken := nodes(48)
	broken["divergences.yaml"] += "  dv-x: [\n"
	_, err = platform.Load(tree(broken), b1)
	if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "nodes") {
		t.Errorf("Load = %v, want a file past the tree's nodes left refused before it is parsed", err)
	}
}

// wide and many are limits no test tree reaches.
const wide, many = 1 << 20, 1 << 30

// sized is a divergence register of n entries.
func sized(n int) string {
	var b strings.Builder
	b.WriteString("apiVersion: roost/v1\nkind: Divergences\nentries:\n")
	for i := range n {
		fmt.Fprintf(&b, "  dv-%d: {path: x, what: y, from: provisional}\n", i)
	}
	return b.String()
}

func TestStructureBounds(t *testing.T) {
	t.Run("a mapping or sequence at the width limit loads; one wider is refused for its width", func(t *testing.T) {
		// The widest collection of the base tree is the hardware model's ten top-level keys.
		defer platform.SetLimits(16<<20, 64<<20, 1024, 10, many)()
		if _, err := platform.Load(tree(map[string]string{"divergences.yaml": sized(10)}), b1); err != nil {
			t.Errorf("Load = %v at the width limit", err)
		}
		_, err := platform.Load(tree(map[string]string{"divergences.yaml": sized(11)}), b1)
		if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "divergences.yaml") ||
			!strings.Contains(err.Error(), "wide") {
			t.Errorf("Load = %v, want divergences.yaml refused as too wide", err)
		}
	})
	t.Run("a capture's levels wider than the width limit are refused for their width, not parsed into maps", func(t *testing.T) {
		defer platform.SetLimits(384<<10, 64<<20, 1024, 4096, 4<<20)()
		var b strings.Builder
		for i := range 5000 {
			fmt.Fprintf(&b, "x%d: y, ", i)
		}
		edits := edit(bmcSet, "levels: {rly: REL-1.0}", "levels: {"+b.String()+"rly: REL-1.0}")
		_, err := platform.Load(tree(edits), b1)
		if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "wide") {
			t.Errorf("Load = %v, want the levels refused as too wide", err)
		}
	})
	t.Run("the nodes of the whole tree are bounded", func(t *testing.T) {
		defer platform.SetLimits(16<<20, 64<<20, 1024, wide, 200)()
		_, err := platform.Load(tree(nil), b1)
		if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "nodes") {
			t.Errorf("Load = %v, want the tree refused for its node count", err)
		}
	})
}

func TestNotARegularFile(t *testing.T) {
	dir := t.TempDir()
	for name, body := range base {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := platform.Load(root.FS(), b1); err != nil {
		t.Fatalf("Load from an os.Root = %v", err)
	}
	fifo := filepath.Join(dir, "divergences.yaml")
	if err := os.Remove(fifo); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := platform.Load(root.FS(), b1); !errors.Is(err, platform.ErrMalformed) {
		t.Errorf("Load = %v with a FIFO for a file, want it refused before it is opened", err)
	}
}

func TestLoadBounds(t *testing.T) {
	total := 0
	for _, f := range read {
		total += len(base[f])
	}
	largest := len(base["hardware.yaml"])
	t.Run("the bytes read together are bounded", func(t *testing.T) {
		defer platform.SetLimits(largest, total, len(read), wide, many)()
		if _, err := platform.Load(tree(nil), b1); err != nil {
			t.Errorf("Load = %v with every limit exactly met", err)
		}
		platform.SetLimits(largest, total-1, len(read), wide, many)
		_, err := platform.Load(tree(nil), b1)
		if !errors.Is(err, platform.ErrTooLarge) {
			t.Errorf("Load = %v one byte over the total, want too large", err)
		}
	})
	t.Run("the files read are bounded by count", func(t *testing.T) {
		defer platform.SetLimits(largest, total, len(read)-1, wide, many)()
		if _, err := platform.Load(tree(nil), b1); !errors.Is(err, platform.ErrTooLarge) {
			t.Errorf("Load = %v reading one file over the count, want too large", err)
		}
	})
	t.Run("each file is bounded", func(t *testing.T) {
		defer platform.SetLimits(largest-1, total, len(read), wide, many)()
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": base["hardware.yaml"][:largest-1] + secret}), b1)
		if !errors.Is(err, platform.ErrTooLarge) || !strings.Contains(err.Error(), "hardware.yaml") ||
			strings.Contains(err.Error(), secret) {
			t.Errorf("Load = %v for a file one byte over the limit, want too large, naming the file", err)
		}
	})
	t.Run("a directory where a file should be is refused", func(t *testing.T) {
		fsys := dir(tree(map[string]string{"divergences.yaml": ""}), "divergences.yaml")
		if _, err := platform.Load(fsys, b1); !errors.Is(err, platform.ErrMalformed) {
			t.Errorf("Load = %v, want malformed", err)
		}
	})
}

// denying refuses to open one file.
type denying struct {
	fstest.MapFS
	name string
}

func (d denying) Open(name string) (fs.File, error) {
	if name == d.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return d.MapFS.Open(name)
}

func TestUnreadable(t *testing.T) {
	_, err := platform.Load(denying{tree(nil), "divergences.yaml"}, b1)
	if !errors.Is(err, platform.ErrRead) || !strings.Contains(err.Error(), "divergences.yaml") {
		t.Errorf("Load = %v, want the optional file that cannot be read refused, by name", err)
	}
}
