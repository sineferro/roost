// SPDX-License-Identifier: BSD-3-Clause

package record

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/roost/internal/trace"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/testkit"
)

// capped writes a trace of n reads, each to its own path when paths, else to one, each on its own connection when
// conns, else on one.
func capped(t *testing.T, n int, paths, conns bool) string {
	t.Helper()
	w, dir := testTrace(t, "c")
	for i := 1; i <= n; i++ {
		p, c := "/redfish/v1/A", 1
		if paths {
			p = "/redfish/v1/A" + strconv.Itoa(i)
		}
		if conns {
			c = i
		}
		if err := w.Add(trace.Line{Seq: i, T: float64(i), Label: "c", Conn: c, Method: "GET", Path: trace.Text(p),
			RawPath: trace.Text(p), Auth: "none", Status: trace.Status{Code: 200}}); err != nil {
			t.Fatal(err)
		}
	}
	testkit.Must(t, w.Close())
	return dir
}

func TestSummaryCaps(t *testing.T) {
	endpoints, conns := maxEndpoints, maxConnections
	t.Cleanup(func() { maxEndpoints, maxConnections = endpoints, conns })
	maxEndpoints, maxConnections = 4, 4
	for _, c := range []struct {
		name         string
		n            int
		paths, conns bool
		refused      bool
	}{
		{"endpoints at the cap are summarized", 4, true, false, false},
		{"one endpoint past the cap is refused", 5, true, false, true},
		{"connections at the cap are summarized", 4, false, true, false},
		{"one connection past the cap is refused", 5, false, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sum, _, err := summarize(capped(t, c.n, c.paths, c.conns))
			if (err != nil) != c.refused || !c.refused && len(sum.Endpoints) == 0 {
				t.Errorf("summary %v, error %v; want refused %v", sum != nil, err, c.refused)
			}
		})
	}
}

func TestSummaryCutShort(t *testing.T) {
	err := Summarize(Env{Stdout: fullDisk{}}, []string{capped(t, 1, false, false)})
	if exit.Code(err) != int(exit.Internal) {
		t.Errorf("a summary written to a full standard output exits %d, want %d", exit.Code(err), exit.Internal)
	}
}

// fullDisk is a standard output that takes no byte.
type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

// patchedTrace writes a trace of one PATCH whose stored body sets Name and Tag.
func patchedTrace(t *testing.T) string {
	t.Helper()
	w, dir := testTrace(t, "c")
	b, err := w.Put("bodies/1.req", []byte(`{"Name":"n","Tag":"t"}`))
	testkit.Must(t, err)
	b.Type = "application/json"
	if err := w.Add(trace.Line{Seq: 1, T: 1, Label: "c", Conn: 1, Method: "PATCH", Path: "/redfish/v1/A",
		RawPath: "/redfish/v1/A", Auth: "none", ReqBody: &b, Status: trace.Status{Code: 200}}); err != nil {
		t.Fatal(err)
	}
	testkit.Must(t, w.Close())
	return dir
}

// resolves says whether path names members of doc, through objects and into any element of an array.
func resolves(doc any, path []string) bool {
	switch x := doc.(type) {
	case map[string]any:
		if len(path) == 0 {
			return false
		}
		v, ok := x[path[0]]
		return ok && (len(path) == 1 || resolves(v, path[1:]))
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return resolves(e, path) })
	}
	return false
}

// slashed says whether any member name in doc holds a slash.
func slashed(doc any) bool {
	switch x := doc.(type) {
	case map[string]any:
		for k, v := range x {
			if strings.Contains(k, "/") || slashed(v) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, slashed)
	}
	return false
}

// Every property path read from a body names its members, sorted, each once, within the bounds; a body that is not
// JSON gives none.
func FuzzPropertyPaths(f *testing.F) {
	for _, seed := range []string{`{"Boot":{"BootSourceOverrideTarget":"Pxe","BootOrder":["Hdd","Pxe"]},"AssetTag":"t"}`,
		`{"IndicatorLED":"Lit"}`, `{"Members":[{"A":1},{"B":{"C":2}}]}`, `{"a/b":1}`, `[]`, `"x"`, `{`, `{"":{"":1}}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		paths, _ := propertyPaths(data)
		var doc any
		if json.Unmarshal(data, &doc) != nil {
			if len(paths) != 0 {
				t.Fatalf("%d paths from a body that is not JSON", len(paths))
			}
			return
		}
		if len(paths) > maxProperties || !slices.IsSorted(paths) || len(slices.Compact(slices.Clone(paths))) != len(paths) {
			t.Fatalf("paths %q are over the bound, unsorted or repeated", paths)
		}
		// A member name holding a slash cannot be told from two in a path, so such a body is held to its bounds only.
		if slashed(doc) {
			return
		}
		for _, p := range paths {
			if !resolves(doc, strings.Split(p, "/")) {
				t.Fatalf("path %q names no members of the body", p)
			}
		}
	})
}

// A sidecar the summary reads is the one its line records, by length and by hash, in a file with one name.
func TestSummarySidecar(t *testing.T) {
	for _, c := range []struct {
		name    string
		spoil   func(t *testing.T, dir string)
		refused bool
	}{
		{"a sidecar as recorded is read", func(*testing.T, string) {}, false},
		{"a sidecar of another length is refused", func(t *testing.T, dir string) {
			testkit.Must(t, os.WriteFile(filepath.Join(dir, "bodies", "1.req"), []byte(`{"Name":"n"}`), 0o600))
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := patchedTrace(t)
			c.spoil(t, dir)
			sum, _, err := summarize(dir)
			if (err != nil) != c.refused || !c.refused && len(sum.Endpoints) != 1 {
				t.Errorf("summary %v, error %v; want refused %v", sum != nil, err, c.refused)
			}
		})
	}
}

// What a run lost is told in the summary and on standard error, since the figures are of what is left. A whole trace says 0 of
// each, and nothing on standard error.
func TestSummaryOfLoss(t *testing.T) {
	many := make([]int, trace.MaxCut)
	for i := range many {
		many[i] = i + 2
	}
	for _, c := range []struct {
		name      string
		gaps      []int
		stop      trace.Stop
		lost, cut int
		said      string
	}{
		{"a whole trace", nil, trace.Stop{T: 9}, 0, 0, ""},
		{"lines lost in two gaps", []int{4000, 2}, trace.Stop{T: 9}, 4002, 0, "4002 lost lines and 0 cut"},
		{"requests cut, more than a stop names", nil, trace.Stop{T: 9, Cut: many, CutMore: 3}, 0,
			trace.MaxCut + 3, "0 lost lines and 515 cut"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, dir := testTrace(t, "c")
			testkit.Must(t, w.Add(testLine(1)))
			for _, n := range c.gaps {
				testkit.Must(t, w.Gap(trace.Gap{Lost: n, From: 2, To: 3}))
			}
			testkit.Must(t, w.Stop(c.stop))
			testkit.Must(t, w.Close())
			var out, errs bytes.Buffer
			testkit.Must(t, Summarize(Env{Stdout: &out, Stderr: &errs}, []string{dir}))
			var got struct{ Summary, Lost, Cut *int }
			testkit.Must(t, json.Unmarshal(out.Bytes(), &got))
			if got.Lost == nil || got.Cut == nil || *got.Lost != c.lost || *got.Cut != c.cut || *got.Summary != 1 {
				t.Errorf("summary %s; want version 1, %d lost and %d cut", out.Bytes(), c.lost, c.cut)
			}
			if (errs.Len() == 0) != (c.said == "") || !strings.Contains(errs.String(), c.said) {
				t.Errorf("standard error %q, want %q in it", errs.String(), c.said)
			}
		})
	}
}

// A PATCH whose property names are not all listed says so: past the bounds of a body and of an endpoint, and for a body that is
// not stored whole or too long to read.
func TestSummaryPropertiesCut(t *testing.T) {
	names := func(from, to int) []byte {
		m := map[string]int{}
		for i := from; i < to; i++ {
			m["P"+strconv.Itoa(i)] = 1
		}
		b, err := json.Marshal(m)
		testkit.Must(t, err)
		return b
	}
	nested := func(n int) []byte { return []byte(strings.Repeat(`{"N":`, n) + "1" + strings.Repeat("}", n)) }
	for _, c := range []struct {
		name   string
		bodies [][]byte
		reason string
		cut    bool
	}{
		{"as many names as are listed", [][]byte{names(0, maxProperties)}, "", false},
		{"one more", [][]byte{names(0, maxProperties+1)}, "", true},
		{"one more in a second body", [][]byte{names(0, maxProperties), names(5, maxProperties+1)}, "", true},
		{"as deep as is read", [][]byte{nested(maxPropertyDepth + 1)}, "", false},
		{"one deeper", [][]byte{nested(maxPropertyDepth + 2)}, "", true},
		{"a body that is no JSON", [][]byte{[]byte("AssetTag=a")}, "", false},
		{"a body too long to be stored", [][]byte{names(0, 1)}, trace.ReasonSize, true},
		{"no body", [][]byte{nil}, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, dir := testTrace(t, "c")
			for i, body := range c.bodies {
				l := testLine(i + 1)
				l.Method = "PATCH"
				switch {
				case c.reason != "":
					l.ReqBody = &trace.Body{Len: 9, SHA256: fzSum(body), Reason: c.reason}
				case body != nil:
					b, err := w.Put("bodies/"+strconv.Itoa(i+1)+".req", body)
					testkit.Must(t, err)
					l.ReqBody = &b
				}
				testkit.Must(t, w.Add(l))
			}
			testkit.Must(t, w.Close())
			var out bytes.Buffer
			testkit.Must(t, Summarize(Env{Stdout: &out, Stderr: io.Discard}, []string{dir}))
			var got struct {
				Patched []struct{ PropertiesCut bool }
			}
			testkit.Must(t, json.Unmarshal(out.Bytes(), &got))
			if len(got.Patched) != 1 || got.Patched[0].PropertiesCut != c.cut {
				t.Errorf("patched %+v, want its names cut: %t", got.Patched, c.cut)
			}
		})
	}
}

func TestMaxOverlap(t *testing.T) {
	for name, c := range map[string]struct {
		spans map[int][2]float64
		want  int
	}{
		"one that took no time":                    {map[int][2]float64{1: {1, 1}}, 1},
		"one that ends as another begins":          {map[int][2]float64{1: {0, 1}, 2: {1, 2}}, 1},
		"one that took no time as another ends":    {map[int][2]float64{1: {0, 1}, 2: {1, 1}}, 1},
		"one that took no time as another goes on": {map[int][2]float64{1: {0, 2}, 2: {1, 1}, 3: {1.5, 3}}, 2},
	} {
		if got := maxOverlap(c.spans); got != c.want {
			t.Errorf("%s: %d open at once, want %d", name, got, c.want)
		}
	}
}

// lined is the summary of a trace of ls, in order a second apart on one connection.
func lined(t *testing.T, ls []trace.Line) *summary {
	t.Helper()
	w, dir := testTrace(t, "c")
	for i, l := range ls {
		l.Seq, l.T, l.Label, l.Conn, l.RawPath, l.Auth = i+1, float64(i+1), "c", 1, l.Path, "none"
		testkit.Must(t, w.Add(l))
	}
	testkit.Must(t, w.Close())
	sum, _, err := summarize(dir)
	testkit.Must(t, err)
	return sum
}

func TestSessionsCreated(t *testing.T) {
	var ls []trace.Line
	for _, code := range []int{199, 200, 201, 299, 300, 307, 401} {
		ls = append(ls, trace.Line{Method: "POST", Path: sessionPath, Status: trace.Status{Code: code}})
	}
	if got := lined(t, ls).Concurrency.SessionsCreated; got != 3 {
		t.Errorf("%d sessions made, want one for each 2xx answer alone, 3", got)
	}
}

// Each action or upload within the window after the last starts the window again.
func TestFlowWindowStartsAgain(t *testing.T) {
	plain := func(n int) trace.Line {
		return trace.Line{Method: "GET", Path: trace.Text("/redfish/v1/P" + strconv.Itoa(n)), Status: trace.Status{Code: 200}}
	}
	action := trace.Line{Method: "POST", Path: "/redfish/v1/A/Actions/X", Status: trace.Status{Code: 200}}
	ls := []trace.Line{action}
	for n := range flowWindow - 1 {
		ls = append(ls, plain(n))
	}
	ls = append(ls, action)
	for n := range flowWindow + 1 {
		ls = append(ls, plain(flowWindow+n))
	}
	var want []flowStep
	for _, l := range ls[:len(ls)-1] {
		kind := kindNone
		if l.Method == "POST" {
			kind = kindAction
		}
		want = append(want, flowStep{string(l.Method), string(l.Path), kindNames[kind], 1})
	}
	if got := lined(t, ls).Flows; len(got) != 1 || !reflect.DeepEqual(got[0].Steps, want) {
		t.Errorf("flows %+v; want one, of the steps %+v", got, want)
	}
}
