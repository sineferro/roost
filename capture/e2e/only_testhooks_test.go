// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

// A resume goes on with the part that the first run was held to.
func TestOnlyResumed(t *testing.T) {
	const boxes, box, systems = "/redfish/v1/Chassis", "/redfish/v1/Chassis/1", "/redfish/v1/Systems"
	b := serveTree(t, at("/redfish/v1/", rootLinking(boxes, systems)), at(boxes, listing(boxes, box)), at(box, odata(box)),
		at(systems, listing(systems)))
	withCredentials(t)
	out, target := filepath.Join(t.TempDir(), "out"), "https://"+b.Addr()
	first := command(t, fileArgs(t, append(rawArgs(b.Addr(), out, "--max-requests", "5"), "--only", boxes), true)...)
	if first.code != 10 {
		t.Fatalf("the first run exited %d, want 10 (stderr %q)", first.code, first.stderr)
	}
	if got := command(t, "--resume", out, "--target", target, "--max-requests", "100"); got.code != 0 {
		t.Fatalf("the resume exited %d (stderr %q)", got.code, got.stderr)
	}
	d, err := capdir.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	read := map[string]bool{}
	for _, r := range d.Requests {
		read[r.URL] = read[r.URL] || r.Phase == capdir.PhaseCrawl
	}
	if !read[box] || read[systems] || !slices.Equal(d.Capture.Only, []string{boxes}) {
		t.Errorf("read %v, held to %q; want %s and nothing of %s", read, d.Capture.Only, box, systems)
	}
}

// A resume sanitizes by its own settings, so one given no keep-logs drops the entries and one given it keeps them.
func TestKeepLogsResumed(t *testing.T) {
	const log = "/redfish/v1/Logs"
	for _, keep := range []string{"", "true"} {
		b := serveTree(t, at("/redfish/v1/", rootLinking(log)), at(log, `{"@odata.id":"`+log+
			`","@odata.type":"#LogEntryCollection.LogEntryCollection","Members@odata.count":1,"Members":[{"@odata.id":"`+log+
			`/1","@odata.type":"#LogEntry.v1_9_0.LogEntry","Message":"the fan stopped"}]}`))
		withCredentials(t)
		r, key := gitRoost(t), keyFile(t)
		first := asDefault(t, t.Context(), sanitizingArgs(t, "https://"+b.Addr(), "--roost", r, "--key", key, "--no-probes",
			"--max-requests", "3")...)
		if first.code != 10 {
			t.Fatalf("the first run exited %d, want 10 (stderr %q)", first.code, first.stderr)
		}
		raw, _ := rawIn(t, r)
		out := filepath.Join(t.TempDir(), "out")
		args := []string{"--resume", raw, "--target", "https://" + b.Addr(), "--roost", r, "--key", key, "--out", out,
			"--max-requests", "100"}
		if keep != "" {
			args = append(args, "--keep-logs", keep)
		}
		if got := asDefault(t, t.Context(), fileArgs(t, args, false)...); got.code != 0 {
			t.Fatalf("keep-logs %q: the resume exited %d (stderr %q)", keep, got.code, got.stderr)
		}
		if held := bodyHolds(t, out, "the fan stopped"); held != (keep == "true") {
			t.Errorf("keep-logs %q: the entry is held: %v", keep, held)
		}
	}
}
