// SPDX-License-Identifier: BSD-3-Clause

package importer_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/importer"
)

const fansAt = "/redfish/v1/Chassis/1/Fans"

// fansOf is an answer at target listing the fans of those numbers, with tail after its members.
func fansOf(target string, tail string, fans ...int) importer.Record {
	var members []string
	for _, n := range fans {
		members = append(members, fmt.Sprintf(`{"@odata.id":"%s/%d"}`, fansAt, n))
	}
	return importer.Record{Path: target, Status: 200, Body: []byte(`{"@odata.id":"` + fansAt + `","Members":[` +
		strings.Join(members, ",") + `]` + tail + `}`)}
}

func nextFans(link string) string { return `,"Members@odata.nextLink":"` + link + `"` }

func storeOf(tb testing.TB, recs ...importer.Record) *importer.Store {
	tb.Helper()
	s, _, err := importer.ImportRecords(recs, importer.Options{Family: "dmtf", Undeclared: true})
	if err != nil {
		tb.Fatal(err)
	}
	return s
}

// A collection is read over every page that the store holds, each member once, and is short where the store lacks some.
func TestPaged(t *testing.T) {
	const count, three = `,"Members@odata.count":5`, `,"Members@odata.count":3`
	page := func(n int) string { return fmt.Sprintf("%s?$skip=%d", fansAt, n) }
	for _, c := range []struct {
		name  string
		recs  []importer.Record // the first is the collection's own answer
		want  []int
		link  string
		lacks string // a page, or, with none missing, members that it counts
	}{
		{"three pages", []importer.Record{fansOf(fansAt, count+nextFans(page(2)), 1, 2), fansOf(page(2), nextFans(page(4)), 3, 4),
			fansOf(page(4), "", 5)}, []int{1, 2, 3, 4, 5}, "", ""},
		{"pages of a collection asked for with a slash", []importer.Record{fansOf(fansAt+"/", nextFans(page(2)), 1, 2),
			fansOf(page(2), "", 3)}, []int{1, 2, 3}, "", ""},
		{"pages asked for with a slash", []importer.Record{fansOf(fansAt, nextFans(fansAt+"/?$skip=2"), 1, 2),
			fansOf(fansAt+"/?$skip=2", "", 3)}, []int{1, 2, 3}, "", ""},
		{"an absolute link", []importer.Record{fansOf(fansAt, nextFans("https://rvbmc.example"+page(2)), 1, 2),
			fansOf(page(2), "", 3)}, []int{1, 2, 3}, "", ""},
		{"a link by a token", []importer.Record{fansOf(fansAt, nextFans(fansAt+"?$skiptoken=rv"), 1, 2),
			fansOf(fansAt+"?$skiptoken=rv", "", 3)}, []int{1, 2, 3}, "", ""},
		{"a first page that gives more than its link steps by", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2, 3),
			fansOf(page(2), "", 3, 4)}, []int{1, 2, 3, 4}, "", ""},
		{"pages of a collection asked for at another path than its own", []importer.Record{
			fansOf("/redfish/v1/Rv", nextFans(page(2)), 1, 2), fansOf(page(2), "", 3)}, []int{1, 2, 3}, "", ""},
		{"no pages", []importer.Record{fansOf(fansAt, "", 1, 2)}, []int{1, 2}, "", ""},
		{"no pages and fewer than the count", []importer.Record{fansOf(fansAt, count, 1, 2)}, []int{1, 2}, "", "members"},
		{"a page that is not there", []importer.Record{fansOf(fansAt, count+nextFans(page(2)), 1, 2)}, []int{1, 2}, "", "a page"},
		{"a second page that is not there", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2),
			fansOf(page(2), nextFans(page(4)), 3, 4)}, []int{1, 2, 3, 4}, "", "a page"},
		{"a page that failed", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2),
			{Path: page(2), Status: 500, Body: fansOf("", "", 3).Body}}, []int{1, 2}, "", "a page"},
		{"a page that is no strict JSON", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2),
			fansOf(page(2), `,"Id":1,"Id":2`, 3)}, []int{1, 2}, "", "a page"},
		{"a page with no members", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2),
			{Path: page(2), Status: 200, Body: []byte(`{"Id":"x"}`)}}, []int{1, 2}, "", "a page"},
		{"a page that leads back to itself", []importer.Record{fansOf(fansAt, nextFans(page(2)), 1, 2),
			fansOf(page(2), nextFans(page(2)), 3)}, []int{1, 2, 3}, "", "a page"},
		{"a link back to the collection", []importer.Record{fansOf(fansAt, nextFans(fansAt), 1, 2)}, []int{1, 2}, "", "a page"},
		{"a last page that links back to the collection, with the count met", []importer.Record{
			fansOf(fansAt, three+nextFans(page(2)), 1, 2), fansOf(page(2), nextFans(fansAt), 3)}, []int{1, 2, 3}, "", ""},
		{"a last page that links back to itself, with the count met", []importer.Record{
			fansOf(fansAt, three+nextFans(page(2)), 1, 2), fansOf(page(2), nextFans(page(2)), 3)}, []int{1, 2, 3}, "", ""},
		{"a last page that links back, with the count not met", []importer.Record{fansOf(fansAt, count+nextFans(page(2)), 1, 2),
			fansOf(page(2), nextFans(fansAt), 3)}, []int{1, 2, 3}, "", "members"},
		{"a link back to the collection of none, which counts none", []importer.Record{
			fansOf(fansAt, `,"Members@odata.count":0`+nextFans(fansAt))}, nil, "", ""},
		{"a page that is not there, with the count met", []importer.Record{fansOf(fansAt, three+nextFans(page(3)), 1, 2, 3)},
			[]int{1, 2, 3}, "", "a page"},
		{"another resource that is not there, with the count met", []importer.Record{
			fansOf(fansAt, three+nextFans(fansAt+"/Next"), 1, 2, 3)}, []int{1, 2, 3}, "", "a page"},
		{"a page of another collection", []importer.Record{fansOf(fansAt, nextFans("/redfish/v1/Rv?$skip=2"), 1, 2),
			fansOf("/redfish/v1/Rv?$skip=2", "", 3)}, []int{1, 2}, "", "a page"},
		{"pages that hold fewer than the count", []importer.Record{fansOf(fansAt, count+nextFans(page(2)), 1, 2),
			fansOf(page(2), "", 3)}, []int{1, 2, 3}, "", "members"},
		{"a next page that is a resource", []importer.Record{fansOf(fansAt, count+nextFans(fansAt+"/Next"), 1, 2),
			fansOf(fansAt+"/Next", "", 3)}, []int{1, 2}, fansAt + "/Next", ""},
		{"a next page that is a resource not there", []importer.Record{fansOf(fansAt, nextFans(fansAt+"/Next"), 1, 2)},
			[]int{1, 2}, "", "a page"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := storeOf(t, c.recs...)
			r, held := s.Resource(c.recs[0].Path)
			spent := 0
			got, ok, err := s.Paged(r, func(n int) error { spent += n; return nil })
			want := make([]string, len(c.want))
			for i, n := range c.want {
				want[i] = fmt.Sprintf("%s/%d", fansAt, n)
			}
			own := strings.Count(string(c.recs[0].Body), `{"@odata.id"`) - 1
			if ids := idsOf(t, got.Members); !held || !ok || err != nil || !slices.Equal(ids, want) || got.Next != c.link ||
				got.Short != (c.lacks == "a page") || got.Over != (c.lacks == "members") || got.Own != own {
				t.Errorf("Paged = %q, %+v, %v, %v; want %q, link %q, lacking %q", ids, got, ok, err, want, c.link, c.lacks)
			}
			if len(c.want) > got.Own && spent < len(c.recs[1].Body) {
				t.Errorf("%d bytes were counted for the pages", spent)
			}
		})
	}
	t.Run("the bytes of a page may end the read", func(t *testing.T) {
		s := storeOf(t, fansOf(fansAt, nextFans(page(1)), 1), fansOf(page(1), "", 2))
		r, _ := s.Resource(fansAt)
		full := errors.New("full")
		if _, _, err := s.Paged(r, func(int) error { return full }); !errors.Is(err, full) {
			t.Errorf("err = %v, want %v", err, full)
		}
	})
	t.Run("members that name themselves by nothing are each kept", func(t *testing.T) {
		s := storeOf(t,
			importer.Record{Path: fansAt, Status: 200, Body: []byte(`{"Members":[{"Id":"1"}]` + nextFans(page(1)) + `}`)},
			importer.Record{Path: page(1), Status: 200, Body: []byte(`{"Members":[{"Id":"2"},{"Id":"2"}]}`)})
		r, _ := s.Resource(fansAt)
		got, _, err := s.Paged(r, func(int) error { return nil })
		if err != nil || len(got.Members) != 3 || got.Short {
			t.Errorf("Paged = %+v, %v; want three members", got, err)
		}
	})
	t.Run("what lists no members is no collection", func(t *testing.T) {
		for _, body := range []string{`{"Id":"1"}`, `{"Members":null}`, `{"Members":{"a":1}}`, `[]`} {
			s := storeOf(t, importer.Record{Path: fansAt, Status: 200, Body: []byte(body)})
			r, _ := s.Resource(fansAt)
			if got, ok, err := s.Paged(r, func(int) error { return nil }); ok || err != nil {
				t.Errorf("%s: Paged = %+v, %v, %v", body, got, ok, err)
			}
		}
	})
}

// idsOf are what the members name themselves by.
func idsOf(tb testing.TB, members []json.RawMessage) []string {
	tb.Helper()
	out := make([]string, len(members))
	for i, m := range members {
		var e struct {
			ID string `json:"@odata.id"`
		}
		if err := json.Unmarshal(m, &e); err != nil {
			tb.Fatal(err)
		}
		out[i] = e.ID
	}
	return out
}

// A machine's collection is cut short beside its capture where its own body says that more belongs to it and the capture has it.
func TestCutBeside(t *testing.T) {
	const count = `,"Members@odata.count":3`
	link := nextFans(fansAt + "?$skip=2")
	paged := []importer.Record{fansOf(fansAt, count+link, 1, 2), fansOf(fansAt+"?$skip=2", "", 3)}
	for _, c := range []struct {
		name             string
		machine, capture []importer.Record
		cut              bool
	}{
		{"a first page with its link", paged[:1], paged, true},
		{"a first page with its count alone", []importer.Record{fansOf(fansAt, count, 1, 2)}, paged, true},
		{"a first page with its link alone", []importer.Record{fansOf(fansAt, link, 1, 2)}, paged, true},
		{"a first page of a collection the capture has with a slash", paged[:1],
			[]importer.Record{fansOf(fansAt+"/", "", 1, 2, 3)}, true},
		{"a first page whose next one the machine holds", paged, paged, false},
		{"the whole list", []importer.Record{fansOf(fansAt, count, 1, 2, 3)}, paged, false},
		{"a list of fewer that counts no more", []importer.Record{fansOf(fansAt, `,"Members@odata.count":2`, 1, 2)}, paged,
			false},
		{"what the capture holds no more of", paged[:1], paged[:1], false},
		{"a collection the capture has not", paged[:1], []importer.Record{fansOf("/redfish/v1/Rv", "", 1, 2, 3)}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := importer.CutBeside(storeOf(t, c.machine...), storeOf(t, c.capture...))
			if want := map[bool][]string{true: {fansAt}}[c.cut]; !slices.Equal(got, want) {
				t.Errorf("cut %q, want %q", got, want)
			}
		})
	}
}

// FuzzPaged holds that whatever the links of two pages are, the pages are read to an end, no member is lost or taken twice, and
// a link that is left leads to no query.
func FuzzPaged(f *testing.F) {
	for _, l := range []string{fansAt + "?$skip=1", fansAt + "/?$skip=1", fansAt, "", "?", "https://h" + fansAt + "?$skip=1",
		fansAt + "?$skip=2", "/redfish/v1/Rv", "#", fansAt + "#/x"} {
		f.Add(l, fansAt+"?$skip=2")
		f.Add(fansAt+"?$skip=1", l)
	}
	f.Fuzz(func(t *testing.T, first, second string) {
		quote := func(s string) string {
			b, err := json.Marshal(s)
			if err != nil {
				t.Skip()
			}
			return `,"Members@odata.nextLink":` + string(b)
		}
		s, _, err := importer.ImportRecords([]importer.Record{fansOf(fansAt, quote(first), 1),
			fansOf(fansAt+"?$skip=1", quote(second), 1, 2), fansOf(fansAt+"?$skip=2", "", 3),
			fansOf("/redfish/v1/Rv", "", 4)}, importer.Options{Family: "dmtf", Undeclared: true})
		if err != nil {
			t.Skip()
		}
		r, _ := s.Resource(fansAt)
		got, ok, err := s.Paged(r, func(int) error { return nil })
		if !ok && err == nil {
			t.Skip()
		}
		ids := idsOf(t, got.Members)
		link, _, _ := strings.Cut(got.Next, "#")
		if err != nil || len(ids) == 0 || len(ids) > 3 || ids[0] != fansAt+"/1" ||
			len(slices.Compact(slices.Clone(ids))) != len(ids) || strings.Contains(link, "?") {
			t.Fatalf("members %q, link %q, %v", ids, link, err)
		}
	})
}
