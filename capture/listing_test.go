// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
)

// A listing that the link limits cut says so, and a run that does not find its own session in one warns of it.
func TestCutListing(t *testing.T) {
	const listed = `{"Members":[{"@odata.id":"/s/1"},{"@odata.id":"/s/2"},{"@odata.id":"/s/3"}]}`
	for _, c := range []struct {
		most        int
		own         string
		cut, warned bool
	}{
		{3, "/s/3", false, false}, {3, "/s/4", false, false}, {2, "/s/2", true, false}, {2, "/s/3", true, true},
	} {
		lim := Limits{MaxLinks: c.most, MaxLinkBytes: math.MaxInt64}
		if l := collection([]byte(listed), lim); l.cut != c.cut || l.members != 3 || len(l.ids) != c.most {
			t.Errorf("at most %d links: %+v, want cut %v", c.most, l, c.cut)
		}
		var log bytes.Buffer
		s := &state{r: &Run{Limits: lim, Log: slog.New(slog.NewTextHandler(&log, nil))}}
		s.snapshotOf(reply{resp: &wire.Response{Status: http.StatusOK, Body: []byte(listed)}}, []string{c.own})
		if got := strings.Contains(log.String(), "level=WARN"); got != c.warned || strings.Contains(log.String(), "/s/") {
			t.Errorf("at most %d links, own %s: warned %v, want %v without a path: %s", c.most, c.own, got, c.warned, &log)
		}
	}
}
