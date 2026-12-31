// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/crawl"
	"github.com/sineferro/roost/format/capdir"
)

// crawled drives the crawl of a BMC that answers each URL with body's text for it, linking links from the service root, and
// returns the URLs asked for and the collections capped. A crawl past most requests is one without an end.
func crawled(t *testing.T, most int, lim Limits, links []string, body func(url string) string) ([]string, []capdir.Cap) {
	t.Helper()
	lim.MaxLinks, lim.MaxLinkBytes = math.MaxInt-1, math.MaxInt64
	c, root := newCrawler(sessionsPath, nil, crawl.Scope{})
	if err := c.intake(lim, root, []byte(linking(links, ""))); err != nil {
		t.Fatal(err)
	}
	var asked []string
	for it := c.pop(); it != nil; it = c.pop() {
		if asked = append(asked, it.url); len(asked) > most {
			t.Fatalf("the crawl is not over after %d requests, the last for %s", most, it.url)
		}
		it.sent = true
		c.count(it)
		if err := c.intake(lim, it, []byte(body(it.url))); err != nil {
			t.Fatal(err)
		}
	}
	_, caps := c.settle()
	return asked, caps
}

// pageOf is the number of the page of coll that url asks for, from 0, and whether it asks for one.
func pageOf(coll, url string) (n int, ok bool) {
	rest, ok := strings.CutPrefix(url, coll)
	if !ok || rest != "" && !strings.HasPrefix(rest, "?p=") {
		return 0, false
	}
	_, _ = fmt.Sscanf(rest, "?p=%d", &n)
	return n, true
}

// TestPagingWithoutEnd pins that a collection whose pages do not end is given up, listed as capped, and that the crawl goes
// on to what comes after it.
func TestPagingWithoutEnd(t *testing.T) {
	const after = "/redfish/v1/Z"
	id := func(path string) string { return `{"@odata.id":"` + path + `"}` }
	for name, c := range map[string]struct {
		coll string
		// members is the Members array of page n, and none when empty
		members func(n int) string
		pages   int // the most pages asked for
	}{
		"the first page again and again": {"/redfish/v1/C", func(int) string { return id("/redfish/v1/C/1") }, 2},
		"a new member on each page":      {"/redfish/v1/C", func(n int) string { return id(fmt.Sprint("/redfish/v1/C/", n)) }, 5},
		"a new member outside the service on each page": {"/redfish/v1/C",
			func(n int) string { return id(fmt.Sprint("/elsewhere/", n)) }, maxPages + 1},
		"members with no link":   {"/redfish/v1/C", func(int) string { return `{"Name":"x"}` }, maxPages + 1},
		"no members after first": {"/redfish/v1/C", func(int) string { return "" }, 2},
		"a new member on each page, of a collection no member cap holds": {"/redfish/v1/Registries",
			func(n int) string { return id(fmt.Sprint("/redfish/v1/Registries/", n)) }, maxPages + 1},
	} {
		for _, nextFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, its nextLink first %v", name, nextFirst), func(t *testing.T) {
				asked, caps := crawled(t, 3*maxPages, Limits{MaxMembers: 5}, []string{c.coll, after}, func(url string) string {
					n, ok := pageOf(c.coll, url)
					if !ok {
						return "{}"
					}
					members := []string{fmt.Sprintf(`"@odata.nextLink":"%s?p=%d"`, c.coll, n+1)}
					if m := c.members(n); m != "" {
						members = append(members, `"Members":[`+m+`]`)
					}
					if !nextFirst {
						slices.Reverse(members)
					}
					return "{" + strings.Join(members, ",") + "}"
				})
				pages := 0
				for _, url := range asked {
					if _, ok := pageOf(c.coll, url); ok {
						pages++
					}
				}
				if pages != c.pages || !slices.Contains(asked, after) {
					t.Errorf("%d pages asked for, want %d, and then %s", pages, c.pages, after)
				}
				if len(caps) != 1 || caps[0].Collection != c.coll {
					t.Errorf("caps %+v, want %s alone", caps, c.coll)
				}
			})
		}
	}
}

// TestPagedCollectionWhole pins that a long collection is read to its end, a page whose members were all queued by other
// links among it, and is not listed as capped.
func TestPagedCollectionWhole(t *testing.T) {
	const coll, pages, each = "/redfish/v1/C", 40, 50
	member := func(i int) string { return fmt.Sprint(coll, "/", i) }
	links := []string{coll}
	for i := each; i < 2*each; i++ { // the second page's
		links = append(links, member(i))
	}
	asked, caps := crawled(t, 2*pages*each, Limits{MaxMembers: DefaultMaxMembers}, links, func(url string) string {
		n, ok := pageOf(coll, url)
		if !ok {
			return "{}"
		}
		var members []string
		for i := n * each; i < (n+1)*each; i++ {
			members = append(members, `{"@odata.id":"`+member(i)+`"}`)
		}
		body := `{"Members":[` + strings.Join(members, ",") + `]`
		if n < pages-1 {
			body += fmt.Sprintf(`,"Members@odata.nextLink":"%s?p=%d"`, coll, n+1)
		}
		return body + "}"
	})
	if len(asked) != pages+pages*each || len(caps) != 0 {
		t.Errorf("%d requests, caps %+v; want %d, none capped", len(asked), caps, pages+pages*each)
	}
}
