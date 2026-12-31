// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/libhootl/testing/await"
	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

const (
	tlBad  = "is not a valid tool: "
	tlHead = "apiVersion: roost/v1\nkind: Tool\n"
	tlBld  = "build:\n  steps:\n    - [go, build, -o, \"{install}/probe\", .]\n  exe: probe\n"
	tlRun  = "run:\n  argv: [\"{auth}\", --url, \"{url}\", \"{args}\"]\n  auth: {basic: [--login-file, \"{login-file}\"]}\n"
	tlOK   = tlHead + tlBld + tlRun + "output: json\n"

	tlSum = "3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a3f2a"
	tlPre = tlHead + "prebuilt:\n  path: /opt/site/bin/sometool\n  sha256: " + tlSum + "\n" +
		"run:\n  argv: [--host, \"{addr}\", --insecure, \"{auth}\", \"{args}\"]\n" +
		"  auth: {basic: [--credentials, \"{login-file}\"]}\noutput: text\n"

	tlFull = tlHead + `build:
  src: probe
  steps:
    - [go, build, -trimpath, -o, "{install}/probe", .]
    - [cp, "{src}/extra", "{install}/extra"]
  exe: probe
  timeout: 5m
run:
  argv: ["{auth}", -k, --url, "{url}", "{data}", "{args}"]
  auth:
    basic: [--login-file, "{login-file}", --auth, basic]
    session: [--login-file, "{login-file}", --auth, session]
    token: [--token-file, "{token-file}"]
  env: {LC_ALL: C, HERE: "{install}", WHERE: "{addr}"}
  timeout: 1m
output: json
`
)

// tlWith is body with the first old replaced by new; an old it lacks is a mistake in the row.
func tlWith(body, old, new string) string {
	if !strings.Contains(body, old) {
		panic("the row replaces " + old + ", which the tool lacks")
	}
	return strings.Replace(body, old, new, 1)
}

// tlRoost is a roost holding the tools given by file name, and the files given by path.
func tlRoost(t *testing.T, tools map[string]string, files map[string]string) string {
	t.Helper()
	all := map[string]string{}
	for n, b := range tools {
		all["tools/"+n] = b
	}
	for n, b := range files {
		all[n] = b
	}
	return made(t, all)
}

// each is what EachTool says of the roost at dir.
func each(t *testing.T, dir string) error {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	return r.EachTool(func(string, *toolfile.Tool) error { return nil })
}

// tlSource is a roost of the tool a whose source directory is filled by fill, which is given the directory.
func tlSource(t *testing.T, fill func(dir string)) error {
	t.Helper()
	dir := tlRoost(t, map[string]string{"a.yaml": tlOK}, nil)
	src := filepath.Join(dir, "tools", "a")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	fill(src)
	return checks(dir)
}

// tlTouch makes an empty file name in dir and says where.
func tlTouch(dir, name string) string {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		panic(err)
	}
	return p
}

func TestToolOfAnotherKind(t *testing.T) {
	t.Run("a tool is no machine and no scenario", func(t *testing.T) {
		if _, err := machinefile.Read([]byte(tlOK)); !errors.Is(err, yamlfile.ErrKind) {
			t.Errorf("machinefile.Read = %v, want %v", err, yamlfile.ErrKind)
		}
		if _, err := scenariofile.Read([]byte(tlOK)); !errors.Is(err, yamlfile.ErrKind) {
			t.Errorf("scenariofile.Read = %v, want %v", err, yamlfile.ErrKind)
		}
	})
	t.Run("a machine is no tool", func(t *testing.T) {
		if _, err := toolfile.Read([]byte(root)); !errors.Is(err, yamlfile.ErrKind) {
			t.Errorf("toolfile.Read = %v, want %v", err, yamlfile.ErrKind)
		}
	})
	t.Run("a tool where a machine belongs is refused by the check", func(t *testing.T) {
		err := checks(made(t, map[string]string{"machines/m.yaml": tlOK}))
		if !errors.Is(err, yamlfile.ErrKind) || !strings.Contains(err.Error(), "machines/m.yaml") {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("a machine where a tool belongs is refused by the check", func(t *testing.T) {
		err := checks(made(t, map[string]string{"tools/t.yaml": root}))
		if !errors.Is(err, yamlfile.ErrKind) || !strings.Contains(err.Error(), "tools/t.yaml") {
			t.Errorf("Check = %v", err)
		}
	})
}

func TestToolLayout(t *testing.T) {
	t.Run("a roost of tools, one with a source directory, checks", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"probe.yaml": tlFull, "text.yaml": tlPre},
			map[string]string{"tools/probe/go.mod": "module x\n", "tools/probe/sub/main.go": "package main\n"})
		if err := checks(dir); err != nil {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("a roost with no tools directory has none", func(t *testing.T) {
		r, err := roostdir.Open(made(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		n := 0
		if err := r.EachTool(func(string, *toolfile.Tool) error { n++; return nil }); err != nil || n != 0 {
			t.Errorf("EachTool = %v after %d tools", err, n)
		}
	})
	t.Run("each tool is given in name order, and by name", func(t *testing.T) {
		r, err := roostdir.Open(tlRoost(t, map[string]string{"b.yaml": tlPre, "a.yaml": tlOK, ".hidden": "x"}, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		var got []string
		if err := r.EachTool(func(name string, tool *toolfile.Tool) error {
			got = append(got, name+" "+tool.Output)
			return nil
		}); err != nil || !slices.Equal(got, []string{"a json", "b text"}) {
			t.Errorf("EachTool = %v after %v", err, got)
		}
		if tool, err := r.Tool("b"); err != nil || tool.Output != "text" {
			t.Errorf("Tool(b) = %+v, %v", tool, err)
		}
		for _, name := range []string{"gone", "../a", "", "a.yaml", "a/b"} {
			if tool, err := r.Tool(name); err == nil {
				t.Errorf("Tool(%q) = %+v", name, tool)
			}
		}
	})
	t.Run("EachTool stops at the first error f returns", func(t *testing.T) {
		r, err := roostdir.Open(tlRoost(t, map[string]string{"a.yaml": tlOK, "b.yaml": tlPre}, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		stop, n := errors.New("stop"), 0
		if err := r.EachTool(func(string, *toolfile.Tool) error { n++; return stop }); err != stop || n != 1 {
			t.Errorf("EachTool = %v after %d tools", err, n)
		}
	})
	t.Run("a tool refused is named by its file, quoting nothing", func(t *testing.T) {
		err := checks(tlRoost(t, map[string]string{"t.yaml": tlWith(tlOK, "output: json", "output: HUNTER2")}, nil))
		const want = "roost: tools/t.yaml is not a valid tool: /output: an output that is neither json nor text"
		if !errors.Is(err, toolfile.ErrInvalid) || !testkit.Says(err.Error(), want) {
			t.Errorf("Check = %v, want %q", err, want)
		}
	})
	t.Run("65 source directories are refused as too many, not as orphans", func(t *testing.T) {
		files := map[string]string{}
		for i := range 65 {
			files[fmt.Sprintf("tools/d%d/x", i)] = "x"
		}
		if err := checks(tlRoost(t, nil, files)); !errors.Is(err, roostdir.ErrTooMany) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrTooMany)
		}
	})
	t.Run("a file of a source directory is no tool", func(t *testing.T) {
		r, err := roostdir.Open(tlRoost(t, map[string]string{"a.yaml": tlOK}, map[string]string{"tools/a/inner.yaml": tlPre}))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if tool, err := r.Tool("a/inner"); err == nil {
			t.Errorf("Tool(a/inner) = %+v", tool)
		}
	})
	for _, c := range []struct {
		name  string
		tools map[string]string
		files map[string]string
		want  error
		in    string
	}{
		{"a source directory no tool names", map[string]string{"a.yaml": tlOK}, map[string]string{"tools/b/x": "x"},
			roostdir.ErrToolOrphan, "tools/b"},
		{"an empty source directory no tool names", map[string]string{"a.yaml": tlOK}, map[string]string{"tools/b/.keep": ""},
			roostdir.ErrToolOrphan, "tools/b"},
		{"a source directory in a roost of no tool", nil, map[string]string{"tools/b/x": "x"}, roostdir.ErrToolOrphan, "tools/b"},
		{"a source directory of a tool whose build copies another", map[string]string{"a.yaml": tlOK,
			"b.yaml": tlWith(tlOK, "build:\n", "build:\n  src: a\n")}, map[string]string{"tools/a/x": "x", "tools/b/x": "x"},
			roostdir.ErrToolOrphan, "tools/b"},
		{"a file that is no tool file", map[string]string{"a.yaml": tlOK}, map[string]string{"tools/notes.txt": "x"},
			roostdir.ErrLayout, "tools"},
		{"a tool file of a name that is no tool's", map[string]string{"a b.yaml": tlOK}, nil, roostdir.ErrLayout, "tools"},
		{"a tool file of a name over 64 bytes", map[string]string{strings.Repeat("a", 65) + ".yaml": tlOK}, nil,
			roostdir.ErrLayout, "tools"},
		{"a source directory of a name that is no id", map[string]string{"a.yaml": tlOK}, map[string]string{"tools/a b/x": "x"},
			roostdir.ErrLayout, "tools"},
		{"a source directory of a prebuilt tool's name", map[string]string{"p.yaml": tlPre}, map[string]string{"tools/p/x": "x"},
			roostdir.ErrToolOrphan, "tools/p"},
		{"a source directory that names a source no tool file has", map[string]string{"a.yaml": tlWith(tlOK, "build:\n",
			"build:\n  src: gone\n")}, nil, roostdir.ErrNoSource, "tools/a.yaml"},
		{"a tool of a source directory of another tool's name, that is no directory", map[string]string{
			"a.yaml": tlWith(tlOK, "build:\n", "build:\n  src: b\n"), "b.yaml": tlPre}, nil, roostdir.ErrNoSource,
			"tools/a.yaml"},
	} {
		t.Run(c.name+" is refused", func(t *testing.T) {
			err := checks(tlRoost(t, c.tools, c.files))
			if !errors.Is(err, c.want) || !strings.Contains(fmt.Sprint(err), c.in) {
				t.Errorf("Check = %v, want %v in %q", err, c.want, c.in)
			}
			if err := each(t, tlRoost(t, c.tools, c.files)); c.want != roostdir.ErrNoSource && !errors.Is(err, c.want) {
				t.Errorf("EachTool = %v, want %v", err, c.want)
			}
		})
	}
	t.Run("a tool names the source directory of another", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"a.yaml": tlOK, "b.yaml": tlWith(tlOK, "build:\n", "build:\n  src: a\n")},
			map[string]string{"tools/a/x": "x"})
		if err := checks(dir); err != nil {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("a build names the source directory of a prebuilt tool's name", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"p.yaml": tlPre, "b.yaml": tlWith(tlOK, "build:\n", "build:\n  src: p\n")},
			map[string]string{"tools/p/x": "x"})
		if err := checks(dir); err != nil {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("tools share a source directory of no tool's name", func(t *testing.T) {
		shared := tlWith(tlOK, "build:\n", "build:\n  src: common\n")
		dir := tlRoost(t, map[string]string{"a.yaml": shared, "b.yaml": shared}, map[string]string{"tools/common/x": "x"})
		if err := checks(dir); err != nil {
			t.Errorf("Check = %v", err)
		}
		if err := each(t, dir); err != nil {
			t.Errorf("EachTool = %v", err)
		}
	})
	t.Run("a tool whose source directory is its name's, or another's, or none", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"a.yaml": tlOK, "b.yaml": tlWith(tlOK, "build:\n", "build:\n  src: a\n"),
			"c.yaml": tlOK, "p.yaml": tlPre}, map[string]string{"tools/a/x": "x"})
		r, err := roostdir.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		got := map[string]string{}
		if err := r.EachTool(func(name string, tool *toolfile.Tool) error {
			src, err := r.ToolSource(name, tool)
			got[name] = src
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if want := map[string]string{"a": "a", "b": "a", "c": "", "p": ""}; !maps.Equal(got, want) {
			t.Errorf("ToolSource gave %v, want %v", got, want)
		}
	})
	t.Run("a link where the tools directory belongs is refused, not followed", func(t *testing.T) {
		dir := made(t, nil)
		out := t.TempDir()
		if err := os.Symlink(out, filepath.Join(dir, "tools")); err != nil {
			t.Fatal(err)
		}
		if err := checks(dir); !errors.Is(err, roostdir.ErrLayout) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrLayout)
		}
	})
	t.Run("a link where a tool file belongs is refused, not followed", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"b.yaml": tlOK}, nil)
		out := filepath.Join(t.TempDir(), "out.yaml")
		write(t, out, tlOK)
		if err := os.Symlink(out, filepath.Join(dir, "tools", "a.yaml")); err != nil {
			t.Fatal(err)
		}
		if err := checks(dir); !errors.Is(err, roostdir.ErrLayout) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrLayout)
		}
	})
	t.Run("a link where a source directory belongs is refused, not followed", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"a.yaml": tlOK}, nil)
		if err := os.Symlink(t.TempDir(), filepath.Join(dir, "tools", "a")); err != nil {
			t.Fatal(err)
		}
		if err := checks(dir); !errors.Is(err, roostdir.ErrLayout) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrLayout)
		}
	})
	t.Run("a FIFO where a tool file belongs is refused, not waited on", func(t *testing.T) {
		dir := tlRoost(t, map[string]string{"b.yaml": tlOK}, nil)
		if err := syscall.Mkfifo(filepath.Join(dir, "tools", "a.yaml"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- checks(dir) }()
		if err := await.Within(t, done, "Check to refuse a FIFO"); !errors.Is(err, roostdir.ErrLayout) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrLayout)
		}
	})
	t.Run("a dotfile of the tools directory is skipped, and not counted", func(t *testing.T) {
		files := map[string]string{"tools/.git": "x", "tools/.DS_Store": "x"}
		if err := checks(tlRoost(t, map[string]string{"a.yaml": tlOK}, files)); err != nil {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("a check runs no build", func(t *testing.T) {
		t.Setenv("PATH", "")
		body := tlWith(tlOK, "- [go, build, -o, \"{install}/probe\", .]", "- [no-such-command-here, \"{install}/ran\"]")
		dir := tlRoost(t, map[string]string{"a.yaml": body}, map[string]string{"tools/a/main.go": "package main\n"})
		before := listing(t, dir)
		if err := checks(dir); err != nil {
			t.Errorf("Check = %v", err)
		}
		if after := listing(t, dir); !slices.Equal(before, after) {
			t.Errorf("the check changed the roost: %v then %v", before, after)
		}
	})
}

func TestToolDirectoryLimits(t *testing.T) {
	t.Parallel()
	names := func(n int) map[string]string {
		out := map[string]string{}
		for i := range n {
			out[fmt.Sprintf("t%d.yaml", i)] = tlOK
		}
		return out
	}
	t.Run("64 tool files check; 65 are refused", func(t *testing.T) {
		if err := checks(tlRoost(t, names(64), nil)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := checks(tlRoost(t, names(65), nil)); !errors.Is(err, roostdir.ErrTooMany) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrTooMany)
		}
	})
	t.Run("tool files of 1 MiB in all check; a byte more is refused", func(t *testing.T) {
		files := func() map[string]string {
			out := map[string]string{}
			for i := range 16 {
				out[fmt.Sprintf("t%02d.yaml", i)] = testkit.Pad(tlOK, 64<<10)
			}
			return out
		}
		if err := checks(tlRoost(t, files(), nil)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		past := files()
		past["z.yaml"] = "x"
		if err := checks(tlRoost(t, past, nil)); !errors.Is(err, yamlfile.ErrTotal) {
			t.Errorf("one past: %v, want %v", err, yamlfile.ErrTotal)
		}
	})
	t.Run("a tool file of 64 KiB checks; a byte more is refused", func(t *testing.T) {
		if err := checks(tlRoost(t, map[string]string{"a.yaml": testkit.Pad(tlOK, 64<<10)}, nil)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		err := checks(tlRoost(t, map[string]string{"a.yaml": testkit.Pad(tlOK, 64<<10+1)}, nil))
		if !errors.Is(err, yamlfile.ErrBytes) {
			t.Errorf("one past: %v, want %v", err, yamlfile.ErrBytes)
		}
	})
}

func TestToolSourceLimits(t *testing.T) {
	t.Parallel()
	files := func(n int) func(string) {
		return func(dir string) {
			for i := range n {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0o644); err != nil {
					panic(err)
				}
			}
		}
	}
	t.Run("8192 entries check; 8193 are refused", func(t *testing.T) {
		if err := tlSource(t, files(8192)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := tlSource(t, files(8193)); !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("entries of directories count as files do", func(t *testing.T) {
		dirs := func(n int) func(string) {
			return func(dir string) {
				for i := range n {
					if err := os.Mkdir(filepath.Join(dir, fmt.Sprint(i)), 0o755); err != nil {
						panic(err)
					}
				}
			}
		}
		if err := tlSource(t, dirs(8192)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := tlSource(t, dirs(8193)); !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("entries in subdirectories count with the rest", func(t *testing.T) {
		split := func(n int) func(string) {
			return func(dir string) {
				for i := range 4 {
					sub := filepath.Join(dir, fmt.Sprint("d", i))
					if err := os.Mkdir(sub, 0o755); err != nil {
						panic(err)
					}
					files(n / 4)(sub)
				}
			}
		}
		if err := tlSource(t, split(8188)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := tlSource(t, split(8192)); !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("64 MiB of files check; a byte more is refused", func(t *testing.T) {
		sized := func(second int64) func(string) {
			return func(dir string) {
				for i, n := range []int64{32 << 20, second} {
					if err := os.Truncate(tlTouch(dir, fmt.Sprint(i)), n); err != nil {
						panic(err)
					}
				}
			}
		}
		if err := tlSource(t, sized(32<<20)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := tlSource(t, sized(32<<20+1)); !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("a depth of 32 directories checks; 33 are refused", func(t *testing.T) {
		deep := func(n int) func(string) {
			return func(dir string) {
				p := dir
				for range n {
					p = filepath.Join(p, "d")
				}
				if err := os.MkdirAll(p, 0o755); err != nil {
					panic(err)
				}
				tlTouch(p, "f")
			}
		}
		if err := tlSource(t, deep(32)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if err := tlSource(t, deep(33)); !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("one past: %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("a link in a source directory is refused, not followed", func(t *testing.T) {
		err := tlSource(t, func(dir string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, "l")); err != nil {
				panic(err)
			}
		})
		if !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("a link to a file in a subdirectory of a source directory is refused", func(t *testing.T) {
		err := tlSource(t, func(dir string) {
			if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
				panic(err)
			}
			if err := os.Symlink("../x", filepath.Join(dir, "sub", "l")); err != nil {
				panic(err)
			}
		})
		if !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("a FIFO in a source directory is refused, not waited on", func(t *testing.T) {
		err := tlSource(t, func(dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "p"), 0o600); err != nil {
				panic(err)
			}
		})
		if !errors.Is(err, roostdir.ErrToolSource) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrToolSource)
		}
	})
	t.Run("dotfiles and executables in a source directory are files like the rest", func(t *testing.T) {
		err := tlSource(t, func(dir string) {
			if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("x"), 0o755); err != nil {
				panic(err)
			}
		})
		if err != nil {
			t.Errorf("Check = %v", err)
		}
	})
	t.Run("the error names the directory and quotes nothing", func(t *testing.T) {
		err := tlSource(t, func(dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "HUNTER2"), 0o600); err != nil {
				panic(err)
			}
		})
		if err == nil || strings.Contains(err.Error(), "HUNTER2") || !strings.Contains(err.Error(), "tools/a ") {
			t.Errorf("Check = %v", err)
		}
	})
}

// A roost of the json tool j, which takes basic, session and token and a body, and of the text tool x, which takes basic
// alone and no body; and the step that uses one of them.
func tlUsing(t *testing.T, step string, tools ...string) error {
	t.Helper()
	all := map[string]string{"j.yaml": tlWith(tlFull, "  src: probe\n", ""), "x.yaml": tlPre}
	for _, gone := range tools {
		delete(all, gone+".yaml")
	}
	steps := scSteps("  - client: {tool: x, auth: basic, args: [x]}\n  - client: " + step + "\n")
	return checks(tlRoost(t, all, map[string]string{"scenarios/s.yaml": steps}))
}

func TestToolUse(t *testing.T) {
	for _, c := range []struct{ name, step string }{
		{"a json tool, with every check and save it allows",
			"{tool: j, auth: basic, args: [x], data: {a: 1}, expect: {exit: 0, at: {/a: 1}, " +
				"captured: {json: /redfish/v1, except: [/b]}, contains: [a], excludes: [b]}, " +
				"save: [{name: s, at: /a}, {name: w, answer: true}]}"},
		{"a json tool of a capture of bytes", "{tool: j, auth: basic, args: [x], expect: {captured: {bytes: /redfish/v1}}}"},
		{"a json tool of a token", "{tool: j, auth: token, token: t, args: [x]}"},
		{"a json tool of a session", "{tool: j, auth: session, login: admin, args: [x]}"},
		{"a text tool, with every check it allows", "{tool: x, auth: basic, args: [x], expect: {exit: nonzero, contains: [a], " +
			"excludes: [b], captured: {bytes: /redfish/v1}}}"},
		{"a text tool with an exit alone", "{tool: x, auth: basic, args: [x], expect: {exit: 0}}"},
		{"a built-in client of a tool's name", "{name: j, auth: basic, args: [x]}"},
	} {
		t.Run(c.name+" checks", func(t *testing.T) {
			if err := tlUsing(t, c.step); err != nil {
				t.Errorf("Check = %v", err)
			}
		})
	}
	for _, c := range []struct {
		name, step string
		want       error
	}{
		{"a tool the roost lacks", "{tool: gone, auth: basic, args: [x]}", roostdir.ErrNoTool},
		{"a tool named as its file is", "{tool: x.yaml, auth: basic, args: [x]}", roostdir.ErrNoTool},
		{"a tool named in other case", "{tool: J, auth: basic, args: [x]}", roostdir.ErrNoTool},
		{"an authentication the tool lacks", "{tool: x, auth: session, login: admin, args: [x]}", roostdir.ErrToolUse},
		{"a token the tool lacks", "{tool: x, auth: token, token: t, args: [x]}", roostdir.ErrToolUse},
		{"a body the tool has no place for", "{tool: x, auth: basic, args: [x], data: {a: 1}}", roostdir.ErrToolUse},
		{"a json check of a text tool", "{tool: x, auth: basic, args: [x], expect: {at: {/a: 1}}}", roostdir.ErrToolUse},
		{"a captured json of a text tool", "{tool: x, auth: basic, args: [x], expect: {captured: {json: /redfish/v1}}}",
			roostdir.ErrToolUse},
		{"a saved pointer of a text tool", "{tool: x, auth: basic, args: [x], save: [{name: s, at: /a}]}", roostdir.ErrToolUse},
		{"a saved answer of a text tool", "{tool: x, auth: basic, args: [x], save: [{name: s, answer: true}]}",
			roostdir.ErrToolUse},
		{"a status of a text tool", "{tool: x, auth: basic, args: [x], expect: {status: 200}}", roostdir.ErrToolUse},
		{"a status of a json tool", "{tool: j, auth: basic, args: [x], expect: {status: 200}}", roostdir.ErrToolUse},
	} {
		t.Run(c.name+" is refused", func(t *testing.T) {
			if err := tlUsing(t, c.step); !errors.Is(err, c.want) {
				t.Errorf("Check = %v, want %v", err, c.want)
			}
		})
	}
	t.Run("a tool the roost has no tools directory for is refused", func(t *testing.T) {
		dir := made(t, map[string]string{"scenarios/s.yaml": scSteps("  - client: {tool: j, auth: basic, args: [x]}\n")})
		if err := checks(dir); !errors.Is(err, roostdir.ErrNoTool) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrNoTool)
		}
	})
	t.Run("a tool that is removed is no longer one", func(t *testing.T) {
		if err := tlUsing(t, "{tool: j, auth: basic, args: [x]}", "j"); !errors.Is(err, roostdir.ErrNoTool) {
			t.Errorf("Check = %v, want %v", err, roostdir.ErrNoTool)
		}
	})
	t.Run("the error names the scenario and quotes nothing", func(t *testing.T) {
		err := tlUsing(t, "{tool: HUNTER2, auth: basic, args: [x]}")
		if want := "roost: scenarios/s.yaml names a tool the roost does not have: /steps/1/client"; err == nil ||
			!testkit.Says(err.Error(), want) {
			t.Errorf("Check = %v, want %q", err, want)
		}
	})
}
