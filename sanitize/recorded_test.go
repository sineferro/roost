// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/rules"
)

// FuzzReportRules holds the reader of a report's rule files to its word: whatever the bytes are, it gives no list a run
// could not have made, and where the bytes are a JSON document it gives the list a plain decoder finds.
func FuzzReportRules(f *testing.F) {
	sum := strings.Repeat("ab", 32)
	file := func(name string) string { return `{"name":"` + name + `","version":1,"sha256":"` + sum + `"}` }
	for _, s := range []string{
		`{"report":2,"rules":[` + file("base") + `,` + file("acme") + `]}`,
		`{"report":2,"findings":[{"file":"a","rules":[]},[1,[2]],{}],"rules":[` + file("base") + `],"review":null}`,
		`{"report":2,"rules":[` + file("base") + `],"rules":[` + file("base") + `,` + file("acme") + `]}`,
		`{"rules":[` + file("acme") + `]}`, `{"rules":[` + file("base") + `,` + file("base") + `]}`,
		`{"rules":[{"name":"base","version":0,"sha256":"` + sum + `"}]}`,
		`{"rules":[{"name":"base","version":1,"sha256":"AB"}]}`, `{"rules":[]}`, `{"report":2}`, `[]`, `{`, ``,
		`{"rules":[` + file("base") + `]} trailing`,
		`{"report":2,"macs":["0e11225a4455"],"rules":[` + file("base") + `]}`,
		`{"rules":[` + file("base") + `],"macs":[],"report":2}`,
		`{"report":2,"macs":["0e1122a34455"],"rules":[` + file("base") + `]}`,
		`{"report":3,"guids":["02005e0300a1b2c3"],"rules":[` + file("base") + `]}`,
		`{"report":2,"guids":["0200:5e03:00a1:b2c3"],"rules":[` + file("base") + `]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		rec, err := readRecorded(bytes.NewReader(data), nil)
		if err != nil {
			return
		}
		got := rec.rules
		if len(got) == 0 || len(got) > 17 || got[0].Name != "base" {
			t.Fatalf("read %+v, which no run lists", got)
		}
		for i, r := range got {
			if !naming.ValidSanitizer(r.Name) || r.Version < 1 || len(r.SHA256) != 64 ||
				slices.ContainsFunc(got[:i], func(o rules.Info) bool { return o.Name == r.Name }) {
				t.Fatalf("read %+v, which no run lists", got)
			}
		}
		if slices.ContainsFunc(rec.guids, func(g string) bool { return len(g) != 16 || hwid.Hex(g) != g }) {
			t.Fatalf("read the GUIDs %q, which no run lists", rec.guids)
		}
		var doc map[string]json.RawMessage
		var want []rules.Info
		var macs, guids []string
		if json.Valid(data) {
			if err := json.Unmarshal(data, &doc); err != nil || json.Unmarshal(doc["rules"], &want) != nil ||
				!slices.Equal(want, got) {
				t.Fatalf("read %+v, a decoder finds %+v (%v)", got, want, err)
			}
			if doc["macs"] != nil && json.Unmarshal(doc["macs"], &macs) != nil || !slices.Equal(macs, rec.macs) {
				t.Fatalf("read the addresses %q, a decoder finds %q", rec.macs, macs)
			}
			if doc["guids"] != nil && json.Unmarshal(doc["guids"], &guids) != nil || !slices.Equal(guids, rec.guids) {
				t.Fatalf("read the GUIDs %q, a decoder finds %q", rec.guids, guids)
			}
		}
	})
}

// The rule files are read from a report however many findings come before them: the reader is bounded by what a run
// writes, not by what a list of rule files needs.
func TestRecordedPastFindings(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	doc := reportDoc{Report: 2, Rules: []rules.Info{{Name: "base", Version: 1, SHA256: sum}},
		MACs: []string{"0e11225a4455"}, GUIDs: []string{"02005e0300a1b2c3"}}
	for i := range 1 << 14 {
		doc.Findings = append(doc.Findings, finding{File: "bodies/" + strconv.Itoa(i) + ".json",
			Pointer: "/" + strings.Repeat("Member/", 40), Matcher: "hex", Kind: "shape", SHA256: sum})
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(in+reportSuffix, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, found, err := recordedBeside(in, nil)
	if err != nil || !found || !slices.Equal(got.rules, doc.Rules) || !slices.Equal(got.macs, doc.MACs) ||
		!slices.Equal(got.guids, doc.GUIDs) {
		t.Errorf("a report of %d bytes: %+v, %v, %v; want its rule files and its addresses", len(data), got, found, err)
	}
}

// Only a report of a version that a run writes is read. A later one is told from one that is no report, wherever its version
// stands and whatever its other members have become.
func TestReportVersion(t *testing.T) {
	files := `"rules":[{"name":"base","version":1,"sha256":"` + strings.Repeat("ab", 32) + `"}]`
	for name, c := range map[string]struct {
		doc  string
		want error
	}{
		"this one":                         {`{"report":3,` + files + `}`, nil},
		"this one, its version last":       {`{` + files + `,"report":3}`, nil},
		"the one before":                   {`{"report":2,` + files + `}`, nil},
		"a later one":                      {`{"report":4,"rules":"none"}`, ErrReportVersion},
		"a later one, its version last":    {`{` + files + `,"report":4}`, ErrReportVersion},
		"a later scheme":                   {`{"report":2,` + files + `,"pseudonyms":{"scheme":2,"keyId":"ab"}}`, ErrScheme},
		"this scheme":                      {`{"report":2,` + files + `,"pseudonyms":{"scheme":1,"keyId":"ab"}}`, nil},
		"an earlier one, which none wrote": {`{"report":1,` + files + `}`, errReport},
		"none":                             {`{` + files + `}`, errReport},
		"a version that is no number":      {`{"report":"2",` + files + `}`, errReport},
	} {
		if _, err := readRecorded(strings.NewReader(c.doc), nil); !errors.Is(err, c.want) {
			t.Errorf("a report of %s: %v, want %v", name, err, c.want)
		}
	}
}
