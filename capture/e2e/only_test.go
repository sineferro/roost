// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/program/exit"
)

// A capture of a part of the service reads that part, what is on the way to it, and nothing else, and says of itself which part
// it is.
func TestOnly(t *testing.T) {
	const (
		systems = "/redfish/v1/Systems"
		one     = systems + "/1"
		logs    = one + "/LogServices"
		events  = logs + "/Events"
		entries = events + "/Entries"
		boxes   = "/redfish/v1/Chassis"
		box     = boxes + "/1"
		hidden  = box + "/Sensors" // no resource links it
	)
	b := serveTree(t,
		at("/redfish/v1/", rootLinking(systems, boxes, "/redfish/v1/Managers")),
		at(systems, listing(systems, one)),
		at(one, `{"@odata.id":"`+one+`","LogServices":`+odata(logs)+`,"Memory":`+odata(one+"/Memory")+`}`),
		at(logs, listing(logs, events, logs+"/Dump")),
		at(events, `{"@odata.id":"`+events+`","Entries":`+odata(entries)+`}`),
		at(entries, listing(entries, entries+"/1")), at(entries+"/1", odata(entries+"/1")),
		at(boxes, listing(boxes, box)), at(box, odata(box)), at(hidden, listing(hidden, hidden+"/T1")),
		at(hidden+"/T1", odata(hidden+"/T1")))
	d, _ := runCommand(t, b, "--only", systems+"/*/LogServices/Events,"+hidden, "--pass2", "none")
	var got []string
	for _, r := range d.Requests {
		if r.Phase == "crawl" {
			got = append(got, r.URL)
		}
	}
	slices.Sort(got)
	want := []string{boxes, box, hidden, hidden + "/T1", systems, one, logs, events, entries, entries + "/1"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("crawled %q, want %q", got, want)
	}
	hasLinks(t, d,
		linkFrom(one, "/Memory/@odata.id", one+"/Memory", "skipped", "scope"),
		linkFrom(logs, "/Members/1/@odata.id", logs+"/Dump", "skipped", "scope"),
		linkFrom(events, "/Entries/@odata.id", entries, "fetched", ""))
	if want := []string{systems + "/*/LogServices/Events", hidden}; !slices.Equal(d.Capture.Only, want) {
		t.Errorf("only is %q, want %q", d.Capture.Only, want)
	}
	if d.Capture.Stop != "complete" {
		t.Errorf("stopped %q: a part read whole is complete", d.Capture.Stop)
	}
}

// A path with a query is asked for as it stands, and the members that it gives are not read one by one.
func TestOnlyExpanded(t *testing.T) {
	const box, sensors = "/redfish/v1/Chassis/1", "/redfish/v1/Chassis/1/Sensors"
	b := serveTree(t, at("/redfish/v1/", rootLinking(box)), at(box, `{"@odata.id":"`+box+`","Sensors":`+odata(sensors)+`}`),
		at(sensors, `{"@odata.id":"`+sensors+`","Members":[`+odata(sensors+"/T1")+`]}`), at(sensors+"/T1", odata(sensors+"/T1")))
	d, _ := runCommand(t, b, "--only", sensors+"?$expand=.", "--pass2", "none")
	var got []string
	for _, r := range d.Requests {
		if r.Phase == "crawl" {
			got = append(got, r.URL)
		}
	}
	slices.Sort(got)
	if want := []string{box, sensors + "?$expand=."}; !slices.Equal(got, want) {
		t.Errorf("crawled %q, want %q", got, want)
	}
}

func TestOnlyRefused(t *testing.T) {
	b := serveTree(t, at("/redfish/v1/", rootLinking()))
	withCredentials(t)
	got := command(t, append(cliArgs(t, "https://"+b.Addr(), "plat", "--out", filepath.Join(t.TempDir(), "out")),
		"--only", "/redfish/v1/Sys*")...)
	if got.code != int(exit.Usage) || !strings.Contains(got.stderr, "--only") || len(b.Log()) != 0 {
		t.Errorf("exited %d after %d requests, saying %q; want a usage error and nothing sent", got.code, len(b.Log()),
			got.stderr)
	}
}

// Log entries are dropped as the capture is sanitized, unless capture's file keeps them.
func TestKeepLogs(t *testing.T) {
	const (
		log  = "/redfish/v1/Logs"
		said = "the fan stopped"
	)
	for _, keep := range []string{"false", "true"} {
		b := serveTree(t, at("/redfish/v1/", rootLinking(log)), at(log, `{"@odata.id":"`+log+
			`","@odata.type":"#LogEntryCollection.LogEntryCollection","Members@odata.count":1,"Members":[{"@odata.id":"`+log+
			`/1","@odata.type":"#LogEntry.v1_9_0.LogEntry","Message":"`+said+`"}]}`))
		withCredentials(t)
		out := filepath.Join(t.TempDir(), "out")
		got := asDefault(t, t.Context(), sanitizingArgs(t, "https://"+b.Addr(), "--roost", gitRoost(t), "--out", out,
			"--key", keyFile(t), "--keep-logs", keep, "--pass2", "none")...)
		if got.code != 0 {
			t.Fatalf("keep-logs %s: exit %d (stderr %q)", keep, got.code, got.stderr)
		}
		if held := bodyHolds(t, out, said); held != (keep == "true") {
			t.Errorf("keep-logs %s: the entry is held: %v", keep, held)
		}
	}
}

// bodyHolds says whether a body of the capture at dir holds text.
func bodyHolds(t *testing.T, dir, text string) bool {
	t.Helper()
	d, err := capdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	return slices.ContainsFunc(d.Requests, func(r capdir.Request) bool {
		if r.Body == nil {
			return false
		}
		body, err := d.Body(r)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(body), text)
	})
}
