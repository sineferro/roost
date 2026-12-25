// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"strings"
	"testing"
)

// An answer that is not one JSON document is read for the documents in it, and what cannot be read of it is redacted, so
// what a rule names there is gone from an output called clean; what no rule names stays.
func TestTracePieces(t *testing.T) {
	t.Parallel()
	const serial, host = "ZQ7731XK", "rvrack-0042"
	doc := `{"Model": "Rv One", "SerialNumber": "` + serial + `", "HostName": "` + host + `"}`
	gz := string(gzipped(t, []byte(doc), ""))
	typed := func(typ, body string, more ...string) handLine {
		return withHeaders(get(sys, 200, typ, body), more...)
	}
	for name, c := range map[string]struct {
		line handLine
		kept string // what the answer still holds
	}{
		"cut in a value":   {typed(jsonType, doc[:len(doc)-5]), `"Model": "Rv One"`},
		"cut after them":   {typed(jsonType, doc[:len(doc)-1]+`, "Cou`), `"Model": "Rv One"`},
		"with stray bytes": {typed(jsonType, doc+"\x00\x00"+host), `"Model": "Rv One"`},
		"two in a row":     {typed(jsonType, doc+"\n"+doc), `"Model": "Rv One"`},
		"an event stream": {typed("text/event-stream", "id: 1\ndata: "+doc+"\n\nid: 2\ndata: "+doc+"\n\n"),
			"id: 2\ndata: {\"Model\": \"Rv One\""},
		"an event of lines": {typed("text/event-stream", "data: "+strings.ReplaceAll(doc, ", ", ",\ndata: ")+"\n\n"),
			"\ndata: \"HostName\""},
		"in a page's text":     {typed(textType, "the unit "+doc+" is up"), `the unit {"Model": "Rv One"`},
		"packed, not declared": {typed(jsonType, gz), ""},
		"packed and cut":       {typed(jsonType, gz[:len(gz)-6], "Content-Encoding", "gzip"), ""},
		"an unknown encoding":  {typed(jsonType, doc, "Content-Encoding", "br"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := cleanTrace(t, handTrace(t, handHost, []handLine{c.line}, "", nil))
			goneFrom(t, out, serial)
			goneFrom(t, out, host)
			if got := string(answerAt(t, out, 1)); !strings.Contains(got, c.kept) || got == "" {
				t.Errorf("the answer became %q, want it to hold %q", got, c.kept)
			}
		})
	}
}

// A log entry collection cut short keeps no member, and the lines of the entries it names are dropped, as a whole one's.
func TestTraceCutLog(t *testing.T) {
	t.Parallel()
	const log, note = "/redfish/v1/Systems/1/LogServices/SEL/Entries", "rvspoken words"
	list := `{"@odata.type": "#LogEntryCollection.LogEntryCollection", "Members": [{"@odata.id": "` + log + `/1", "Message": "` +
		note + `"}], "Mem`
	_, out, tr := handled(t, []handLine{get(log, 200, jsonType, list), get(log+"/1", 200, jsonType, `{"Message": "`+note+`"}`),
		get(sys, 200, jsonType, `{}`)})
	nowhere(t, out, []string{note})
	if len(tr.Lines) != 2 {
		t.Errorf("%d lines, want the entry's dropped", len(tr.Lines))
	}
}
